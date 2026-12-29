package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

type postingInput struct {
	EpisodeID string `json:"episode_id"`
}

// Posting queues the texts and the cover that an episode needs on YouTube, TikTok and Instagram.
func (p *Pipeline) Posting(t *store.T, episodeID string, w When) (domain.Job, error) {
	e, err := t.Episode(episodeID)
	if err != nil {
		return domain.Job{}, err
	}
	a, err := t.AgentFor(e.ProjectID, domain.RoleChat)
	if err != nil {
		return domain.Job{}, err
	}
	if a.ModelID == nil {
		return domain.Job{}, domain.Busy("Point the Chat agent to a model first, under Agents and models. It writes the texts and chooses the cover.")
	}
	shots, err := t.EpisodeShots(episodeID)
	if err != nil {
		return domain.Job{}, err
	}
	if !slices.ContainsFunc(shots, func(s store.EpisodeShot) bool { return s.TakeID != "" }) {
		return domain.Job{}, domain.Busy("This episode has no takes yet, so there is no picture for the cover.")
	}
	return t.Enqueue(store.NewJob{ProjectID: e.ProjectID, Type: "posting", Agent: domain.RoleChat, Title: fmt.Sprintf("Posting kit: episode %d, %s", e.Number, e.Title), Priority: w.Priority, RunAfter: w.RunAfter, Input: postingInput{episodeID}})
}

const postingRules = `Write what this episode of a vertical short drama needs to be posted. Write for somebody who scrolls past in one second.
- titles: three different ones, at most 60 characters. A title makes a promise or asks a question the episode answers. No clickbait that isn't true, no emoji, no quotation marks.
- description: for YouTube, two or three short sentences. The first one works alone. End with a question to the viewer.
- tiktok and instagram: one or two short sentences each, in a personal tone, at most 150 characters, without hashtags.
- hashtags: 5 to 8, one word each, starting with #. Mix broad ones for short drama with ones for this story.
- cover_text: 2 to 5 words that stand on the cover. They raise a question.
- cover_frame: the number of the frame that works best as a small picture: one clear face with a strong expression, sharp, not dark, eyes open, with calm space above the head.
Never give away how the episode ends or its last turn.`

type postingAnswer struct {
	domain.Posting
	Frame int `json:"cover_frame"`
}

func postingProblems(a postingAnswer, frames int) (out []string) {
	add := func(f string, x ...any) { out = append(out, fmt.Sprintf(f, x...)) }
	if len(a.Titles) != 3 {
		add("Give exactly three titles.")
	}
	for _, s := range a.Titles {
		if n := utf8.RuneCountInString(s); n > 70 || n < 5 {
			add("The title %q has %d characters. Use 5 to 60.", s, n)
		}
	}
	for name, s := range map[string]string{"tiktok": a.TikTok, "instagram": a.Instagram} {
		if n := utf8.RuneCountInString(s); n > 200 || n < 5 {
			add("The %s text has %d characters. Use at most 150.", name, n)
		}
	}
	if strings.TrimSpace(a.Description) == "" {
		add("The description is empty.")
	}
	if len(a.Hashtags) < 3 || len(a.Hashtags) > 10 {
		add("Give 5 to 8 hashtags.")
	}
	if n := len(strings.Fields(a.CoverText)); n < 1 || n > 6 {
		add("The cover text has %d words. Use 2 to 5.", n)
	}
	if a.Frame < 1 || a.Frame > frames {
		add("Frame %d doesn't exist. Choose 1 to %d.", a.Frame, frames)
	}
	return
}

func (p *Pipeline) posting(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in postingInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	var q strings.Builder
	var e domain.Episode
	media := []domain.AssetFile{}
	err = p.S.Do(ctx, func(t *store.T) (err error) {
		if e, err = t.Episode(in.EpisodeID); err != nil {
			return
		}
		items, err := t.Items(l.project.ID, "")
		if err != nil {
			return
		}
		names := map[string]string{}
		for _, i := range items {
			names[i.ID] = i.Name
		}
		cues, err := episodeCues(t, e.ID)
		if err != nil {
			return err
		}
		fmt.Fprintf(&q, "%s\n\nLanguage: %s\nSeries: %s\n%s\nEpisode %d: %s\n%s\n\n", postingRules, l.project.Language, l.project.Name, l.project.Description, e.Number, e.Title, e.Synopsis)
		for _, c := range cues {
			fmt.Fprintf(&q, "%s\n", c.spec.Action)
			if s := lines(c.spec.Dialogue, names); s != "" {
				q.WriteString(s + "\n")
			}
		}
		shots, err := t.EpisodeShots(e.ID)
		if err != nil {
			return err
		}
		for _, s := range shots {
			if s.TakeID == "" {
				continue
			}
			k, err := t.Take(s.TakeID)
			if err != nil {
				return err
			}
			if k.Media != nil {
				media = append(media, *k.Media)
			}
		}
		return nil
	})
	if err != nil {
		return
	}
	if len(media) == 0 {
		return res, queue.Permanent{Err: errors.New("the episode has no takes any more")}
	}
	// Some frames of every shot, so the model sees all faces without reading the whole film.
	type at struct {
		file    domain.AssetFile
		seconds float64
	}
	from, shown := []at{}, []adapter.Blob{}
	each := max(1, 16/len(media))
	for _, f := range media[:min(len(media), 16)] {
		fs, err := p.frames(ctx, f, 384)
		if err != nil {
			return res, err
		}
		for k := range min(each, len(fs)) {
			i := (2*k + 1) * len(fs) / (2 * min(each, len(fs)))
			from, shown = append(from, at{f, float64(i) / 2}), append(shown, fs[i])
		}
	}
	ask := adapter.ChatRequest{User: q.String(), Images: shown, Schema: inOrder{
		{"titles", arr(typ("string"))}, {"description", typ("string")}, {"tiktok", typ("string")}, {"instagram", typ("string")},
		{"hashtags", arr(typ("string"))}, {"cover_text", typ("string")}, {"cover_frame", typ("integer")}}}
	l.agent.Instructions = "You run the channels of a small studio that makes short dramas."
	var a postingAnswer
	for try := 0; ; try++ {
		if a, err = chat[postingAnswer](ctx, l, ask); err != nil {
			return
		}
		wrong := postingProblems(a, len(shown))
		if len(wrong) == 0 {
			break
		}
		if try == 3 {
			return res, fmt.Errorf("the texts still have problems: %s", strings.Join(wrong, " "))
		}
		ask.User = q.String() + "\n\nYour last answer had these problems. Fix them and keep the rest:\n- " + strings.Join(wrong, "\n- ")
	}
	for i, h := range a.Hashtags {
		a.Hashtags[i] = "#" + strings.ReplaceAll(strings.Trim(strings.TrimSpace(h), "#"), " ", "")
	}
	k := a.Posting
	k.EpisodeID = e.ID
	w, h, err := store.ExportSize(l.project.Aspect)
	if err != nil {
		return
	}
	tmp := filepath.Join(p.S.Root, "tmp")
	if err = os.MkdirAll(tmp, 0o755); err != nil {
		return
	}
	dir, err := os.MkdirTemp(tmp, "cover-")
	if err != nil {
		return
	}
	defer os.RemoveAll(dir)
	words, err := burnTitle(dir, k.CoverText, w, h)
	if err != nil {
		return
	}
	c := from[a.Frame-1]
	made := []domain.AssetFile{}
	drop := func() {
		for _, f := range made {
			p.S.RemoveFile(f)
		}
	}
	for i, extra := range []string{"", words} {
		out := filepath.Join(dir, fmt.Sprintf("%d.jpg", i))
		args := []string{"-v", "error", "-nostdin", "-y", "-protocol_whitelist", "file"}
		if !strings.HasPrefix(c.file.Mime, "image/") {
			args = append(args, "-ss", fmt.Sprintf("%.3f", c.seconds))
		}
		if err = run(ctx, "ffmpeg", append(args, "-i", "file:"+p.S.Abs(c.file), "-vf",
			fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase:flags=lanczos,crop=%d:%d,setsar=1,setpts=0%s", w, h, w, h, extra), "-frames:v", "1", "-q:v", "2", out)...); err != nil {
			drop()
			return
		}
		b, err := os.Open(out)
		if err != nil {
			drop()
			return res, err
		}
		f, err := p.S.WriteFile(l.project, "posting", []string{"cover", "cover-with-text"}[i], b)
		b.Close()
		if err != nil {
			drop()
			return res, err
		}
		made = append(made, f)
	}
	k.Cover, k.Titled = &made[0], &made[1]
	return queue.Result{Output: map[string]any{"titles": k.Titles, "cover_frame": a.Frame}, Discard: drop, Apply: func(t *store.T) error { return t.SavePosting(k) }}, nil
}

// burnTitle draws a few big words in the upper part of a cover, where no app puts its buttons.
func burnTitle(dir, text string, w, h int) (string, error) {
	f, err := burn(dir, "cover.ass", []phrase{{start: 0, end: 3600, text: strings.ToUpper(text)}}, w, h)
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, "cover.ass")
	b, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	l := lookOf(w, h)
	small := fmt.Sprintf(",%d,&H00FFFFFF", l.size)
	big := fmt.Sprintf(",%d,&H00FFFFFF", l.size*3/2)
	s := strings.Replace(string(b), small, big, 1)
	s = strings.Replace(s, fmt.Sprintf(",%d,2,2,%d,%d,%d,1", l.outline, l.left, l.right, l.bottom), fmt.Sprintf(",%d,3,8,%d,%d,%d,1", l.outline+3, l.left, l.right, h*220/1920), 1)
	return f, os.WriteFile(file, []byte(s), 0o644)
}
