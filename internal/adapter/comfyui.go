package adapter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/workflows"
)

// ComfyUI runs a workflow file from workflows/. The model's name selects the file.
type ComfyUI struct{}

type node struct {
	Class  string         `json:"class_type"`
	Inputs map[string]any `json:"inputs"`
}

type listBinding struct {
	Node     string `json:"node"`
	Input    string `json:"input"` // %d is the position, from First
	First    int    `json:"first"`
	Loader   string `json:"loader"`
	LoaderIn string `json:"loader_input"`
	Max      int    `json:"max"`
	Via      *via   `json:"via"`
}

// via is a node between the loader and the input, such as the one that takes a video apart into frames.
type via struct {
	Class string `json:"class_type"`
	Input string `json:"input"`
}

type workflow struct {
	Minor float64                `json:"minor_refs"` // how large references other than faces are sent, as a part of the frame
	Kind  string                 `json:"kind"`
	Graph map[string]node        `json:"graph"`
	Set   map[string][]string    `json:"set"` // value name -> "node.input" places
	Lists map[string]listBinding `json:"lists"`
	Save  string                 `json:"save"` // the node whose file is the result
	// Words are changes to the prompt, as a pattern and what replaces it: each model has its own name for the first reference.
	Words [][2]string `json:"words"`
	// Speech is what to add when the lips follow a recording: nodes, the input that takes the file, and new connections.
	Speech *struct {
		Input string           `json:"input"`
		Graph map[string]node  `json:"graph"`
		Wire  map[string][]any `json:"wire"`
	} `json:"speech"`
}

func loadWorkflow(name string) (w workflow, err error) {
	b, err := workflows.FS.ReadFile(path.Base(name) + ".json")
	if err != nil {
		return w, queue.Permanent{Err: fmt.Errorf("there is no workflow called %q", name)}
	}
	return w, json.Unmarshal(b, &w)
}

// build fills the workflow in. refs holds the server-side names of the uploaded references.
func (w workflow) build(r MediaRequest, refs map[string][]string, speech, prefix string) (map[string]node, error) {
	for _, x := range w.Words {
		re, err := regexp.Compile(x[0])
		if err != nil {
			return nil, fmt.Errorf("the words of this workflow: %w", err)
		}
		r.Prompt = re.ReplaceAllString(r.Prompt, x[1])
	}
	vals := map[string]any{"prompt": r.Prompt, "width": r.Width, "height": r.Height, "frames": r.Frames, "seconds": r.Seconds, "seed": r.Seed, "prefix": prefix}
	for name, places := range w.Set {
		v, ok := vals[name]
		if !ok {
			return nil, fmt.Errorf("workflow sets unknown value %q", name)
		}
		for _, p := range places {
			id, in, _ := strings.Cut(p, ".")
			n, ok := w.Graph[id]
			if !ok {
				return nil, fmt.Errorf("workflow sets %q, but there is no node %s", name, id)
			}
			n.Inputs[in] = v
		}
	}
	if speech != "" {
		if w.Speech == nil {
			return nil, fmt.Errorf("this workflow can't follow a recorded voice")
		}
		for id, n := range w.Speech.Graph {
			w.Graph[id] = n
		}
		put := func(place string, v any) error {
			id, in, _ := strings.Cut(place, ".")
			n, ok := w.Graph[id]
			if !ok {
				return fmt.Errorf("the speech part names node %s, which doesn't exist", id)
			}
			n.Inputs[in] = v
			return nil
		}
		if err := put(w.Speech.Input, speech); err != nil {
			return nil, err
		}
		for place, from := range w.Speech.Wire {
			if err := put(place, from); err != nil {
				return nil, err
			}
		}
	}
	for list, files := range refs {
		b, ok := w.Lists[list]
		if !ok {
			if len(files) > 0 {
				return nil, fmt.Errorf("this workflow takes no %s", list)
			}
			continue
		}
		if len(files) > b.Max {
			return nil, fmt.Errorf("this workflow takes at most %d %s, not %d", b.Max, list, len(files))
		}
		for i, f := range files {
			id := fmt.Sprintf("%s_%d", list, i)
			w.Graph[id] = node{Class: b.Loader, Inputs: map[string]any{b.LoaderIn: f}}
			if b.Via != nil {
				w.Graph[id+"_via"] = node{Class: b.Via.Class, Inputs: map[string]any{b.Via.Input: []any{id, 0}}}
				id += "_via"
			}
			in := b.Input
			if strings.Contains(in, "%d") {
				in = fmt.Sprintf(in, b.First+i)
			}
			w.Graph[b.Node].Inputs[in] = []any{id, 0}
		}
	}
	return w.Graph, nil
}

// fill adds the server's own defaults for required inputs, the way the ComfyUI page does.
func fill(ctx context.Context, m domain.Model, g map[string]node) error {
	info := map[string]map[string]any{}
	for id, n := range g {
		spec, ok := info[n.Class]
		if !ok {
			var out map[string]struct {
				Input struct {
					Required map[string]any `json:"required"`
				} `json:"input"`
			}
			if err := call(ctx, m, "GET", "/api/object_info/"+url.PathEscape(n.Class), nil, &out); err != nil {
				return err
			}
			c, ok := out[n.Class]
			if !ok {
				return queue.Permanent{Err: fmt.Errorf("the ComfyUI server has no %s node", n.Class)}
			}
			spec = c.Input.Required
			info[n.Class] = spec
		}
		for k, raw := range spec {
			if _, ok := n.Inputs[k]; ok {
				continue
			}
			if grows(raw) { // a list of inputs, and none is fine
				continue
			}
			d, ok := defaultOf(raw)
			if !ok {
				return queue.Permanent{Err: fmt.Errorf("node %s (%s) needs a value for %s", id, n.Class, k)}
			}
			n.Inputs[k] = d
		}
	}
	return nil
}

func grows(raw any) bool {
	s, ok := raw.([]any)
	if !ok || len(s) < 2 || s[0] != "COMFY_AUTOGROW_V3" {
		return false
	}
	o, _ := s[1].(map[string]any)
	t, _ := o["template"].(map[string]any)
	return t["min"] == float64(0)
}

func defaultOf(raw any) (any, bool) {
	s, ok := raw.([]any)
	if !ok || len(s) == 0 {
		return nil, false
	}
	if len(s) > 1 {
		if o, ok := s[1].(map[string]any); ok {
			if d, ok := o["default"]; ok {
				return d, true
			}
			if l, ok := o["options"].([]any); ok && len(l) > 0 {
				if x, ok := l[0].(map[string]any); ok {
					return x["key"], true
				}
				return l[0], true
			}
		}
	}
	if l, ok := s[0].([]any); ok && len(l) > 0 {
		return l[0], true
	}
	return nil, false
}

// Shrink makes a picture at most area pixels large. Every reference is read twice and then takes part in every step of
// the render, at a cost that grows with its pixels: a wand on a plain wall costs as much as a face.
func Shrink(ctx context.Context, b Blob, area float64) (Blob, error) {
	f := fmt.Sprintf("min(1,sqrt(%.0f/(iw*ih)))", area)
	c := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-i", "pipe:0", "-vf", fmt.Sprintf("scale='max(32,trunc(iw*%s))':'max(32,trunc(ih*%s))':flags=lanczos", f, f), "-frames:v", "1", "-c:v", "png", "-f", "image2pipe", "pipe:1")
	c.Stdin = bytes.NewReader(b.Data)
	var out, said bytes.Buffer
	c.Stdout, c.Stderr = &out, &said
	if err := c.Run(); err != nil {
		return b, fmt.Errorf("make a reference smaller: %w: %.300s", err, said.Bytes())
	}
	return Blob{Mime: "image/png", Data: out.Bytes(), Minor: b.Minor}, nil
}

func (ComfyUI) upload(ctx context.Context, m domain.Model, b Blob) (string, error) {
	ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "audio/wav": ".wav", "audio/flac": ".flac", "audio/mpeg": ".mp3", "video/mp4": ".mp4"}[b.Mime]
	if ext == "" {
		return "", queue.Permanent{Err: fmt.Errorf("can't send a %s file as a reference", b.Mime)}
	}
	name := fmt.Sprintf("studio-%x%s", sha256.Sum256(b.Data), ext) // the same reference is stored once
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	f, err := w.CreateFormFile("image", name)
	if err != nil {
		return "", err
	}
	f.Write(b.Data)
	w.WriteField("overwrite", "true")
	w.Close()
	req, err := http.NewRequestWithContext(ctx, "POST", m.BaseURL+"/api/upload/image", &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	var out struct {
		Name string `json:"name"`
	}
	if err := send(req, m, &out); err != nil {
		return "", err
	}
	return out.Name, nil
}

type history struct {
	Status struct {
		Str      string  `json:"status_str"`
		Messages [][]any `json:"messages"`
	} `json:"status"`
	Outputs map[string]map[string]any `json:"outputs"`
}

func (c ComfyUI) Media(ctx context.Context, m domain.Model, r MediaRequest, resume string, progress Progress) (Blob, error) {
	parent := ctx
	ctx, stop := context.WithTimeout(ctx, time.Duration(optFloat(m, "timeout_s", max(600, 5*optFloat(m, "expected_s", 200))))*time.Second)
	defer stop()
	w, err := loadWorkflow(m.Model)
	if err != nil {
		return Blob{}, err
	}
	if w.Kind != r.Kind {
		return Blob{}, queue.Permanent{Err: fmt.Errorf("workflow %s makes %s, not %s", m.Model, w.Kind, r.Kind)}
	}
	id, started := "", time.Now()
	if resume != "" {
		if ok, since := c.known(ctx, m, resume); ok {
			id = resume
			if !since.IsZero() { // otherwise a restart of the app shows a render that seems to begin again
				started = since
			}
		}
	}
	if id == "" {
		names := map[string][]string{}
		for list, l := range map[string][]Blob{"images": r.Images, "audio": r.Audio, "videos": r.Videos} {
			for _, b := range l {
				if part := optFloat(m, "minor_refs", w.Minor); list == "images" && b.Minor && part > 0 && part < 1 {
					var err error
					if b, err = Shrink(ctx, b, part*float64(r.Width*r.Height)); err != nil {
						return Blob{}, err
					}
				}
				n, err := c.upload(ctx, m, b)
				if err != nil {
					return Blob{}, err
				}
				names[list] = append(names[list], n)
			}
		}
		speech := ""
		if r.Speech != nil {
			if speech, err = c.upload(ctx, m, *r.Speech); err != nil {
				return Blob{}, err
			}
		}
		g, err := w.build(r, names, speech, "studio/"+time.Now().UTC().Format("20060102-150405"))
		if err != nil {
			return Blob{}, queue.Permanent{Err: err}
		}
		if err := fill(ctx, m, g); err != nil {
			return Blob{}, err
		}
		var out struct {
			ID string `json:"prompt_id"`
		}
		if err := call(ctx, m, "POST", "/api/prompt", map[string]any{"prompt": g}, &out); err != nil {
			return Blob{}, err
		}
		id = out.ID
		progress(0.02, id)
		started = time.Now()
	}
	expect := optFloat(m, "expected_s", 200)
	misses := 0
	for {
		select {
		case <-ctx.Done():
			if queue.Cancelled(parent) || parent.Err() == nil { // stopped by the user or out of time, not a restart
				c.stop(m, id)
			}
			if parent.Err() == nil {
				if c.hangs(m, id) {
					return Blob{}, queue.Down{Err: errors.New("the graphics card stopped answering")}
				}
				return Blob{}, fmt.Errorf("the render took longer than its time limit")
			}
			return Blob{}, ctx.Err()
		case <-time.After(time.Second):
		}
		var h map[string]history
		if err := call(ctx, m, "GET", "/api/history/"+url.PathEscape(id), nil, &h); err != nil {
			if misses++; misses > 30 {
				return Blob{}, err
			}
			continue
		}
		misses = 0
		x, done := h[id]
		if !done {
			// ComfyUI reports steps only over a websocket, so this is an estimate from the usual time.
			progress(min(0.95, 0.02+0.93*time.Since(started).Seconds()/expect), "")
			if int(time.Since(started).Seconds())%15 == 14 {
				if ok, _ := c.known(ctx, m, id); !ok {
					return Blob{}, fmt.Errorf("the ComfyUI server lost this render, probably because it restarted")
				}
			}
			continue
		}
		if x.Status.Str != "success" {
			err := fmt.Errorf("render failed: %s", x.reason())
			if lostCard.MatchString(err.Error()) {
				return Blob{}, queue.Down{Err: err}
			}
			return Blob{}, err
		}
		return c.fetch(ctx, m, x, w.Save)
	}
}

var stopWait = 20 * time.Second // shorter in tests

// What ROCm and CUDA say when the card itself is gone. Running out of memory is not among them.
var lostCard = regexp.MustCompile(`(?i)HIP error|CUDA error|device (is )?lost|fallen off the bus|no (ROCm|CUDA)-capable device|HSA_STATUS_ERROR`)

// hangs reports whether a stopped render is still running after a while. Nothing but a restart ends that.
func (c ComfyUI) hangs(m domain.Model, id string) bool {
	ctx, done := context.WithTimeout(context.Background(), stopWait+10*time.Second)
	defer done()
	time.Sleep(stopWait)
	var q struct {
		Running [][]any `json:"queue_running"`
	}
	if call(ctx, m, "GET", "/api/queue", nil, &q) != nil {
		return true
	}
	return slices.ContainsFunc(q.Running, func(e []any) bool { return len(e) > 1 && e[1] == id })
}

func (h history) reason() string {
	for _, msg := range h.Status.Messages {
		if len(msg) == 2 && msg[0] == "execution_error" {
			if d, ok := msg[1].(map[string]any); ok {
				return fmt.Sprintf("%v: %.500v", d["node_type"], d["exception_message"])
			}
		}
		if len(msg) > 0 && msg[0] == "execution_interrupted" {
			return "it was interrupted on the ComfyUI server"
		}
	}
	return "no reason given"
}

func (ComfyUI) fetch(ctx context.Context, m domain.Model, h history, save string) (Blob, error) {
	for _, v := range h.Outputs[save] {
		l, ok := v.([]any)
		if !ok {
			continue
		}
		for _, f := range l {
			o, ok := f.(map[string]any)
			if !ok || o["filename"] == nil {
				continue
			}
			q := url.Values{}
			for _, k := range []string{"filename", "subfolder", "type"} {
				if s, ok := o[k].(string); ok {
					q.Set(k, s)
				}
			}
			var b []byte
			if err := call(ctx, m, "GET", "/api/view?"+q.Encode(), nil, &b); err != nil {
				return Blob{}, err
			}
			return Blob{Data: b}, nil
		}
	}
	return Blob{}, errors.New("the render finished but saved no file")
}

// known reports whether the server still has this render queued, running or finished.
// known tells whether the server still has a render, and since when if it says so.
func (ComfyUI) known(ctx context.Context, m domain.Model, id string) (ok bool, since time.Time) {
	var h map[string]json.RawMessage
	if call(ctx, m, "GET", "/api/history/"+url.PathEscape(id), nil, &h) == nil && h[id] != nil {
		return true, since
	}
	var q struct {
		Running [][]any `json:"queue_running"`
		Pending [][]any `json:"queue_pending"`
	}
	if err := call(ctx, m, "GET", "/api/queue", nil, &q); err != nil {
		return true, since // can't tell, so don't give up on it
	}
	for _, e := range append(q.Running, q.Pending...) {
		if len(e) > 1 && e[1] == id {
			if len(e) > 3 {
				if x, ok := e[3].(map[string]any); ok {
					if ms, ok := x["create_time"].(float64); ok && ms > 0 {
						since = time.UnixMilli(int64(ms))
					}
				}
			}
			return true, since
		}
	}
	return false, since
}

// stop removes the render from the server's queue, or interrupts it, so it doesn't keep the GPU busy.
func (ComfyUI) stop(m domain.Model, id string) {
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	call(ctx, m, "POST", "/api/queue", map[string]any{"delete": []string{id}}, nil)
	call(ctx, m, "POST", "/api/interrupt", map[string]any{"prompt_id": id}, nil)
}

func (ComfyUI) Chat(context.Context, domain.Model, ChatRequest) (json.RawMessage, error) {
	return nil, ErrUnsupported
}

func (ComfyUI) Measure(context.Context, domain.Model, MeasureRequest) (Measurement, error) {
	return Measurement{}, ErrUnsupported
}

func (ComfyUI) Test(ctx context.Context, m domain.Model) (string, error) {
	w, err := loadWorkflow(m.Model)
	if err != nil {
		return "", err
	}
	var s struct {
		System struct {
			Version string `json:"comfyui_version"`
		} `json:"system"`
	}
	if err := call(ctx, m, "GET", "/api/system_stats", nil, &s); err != nil {
		return "", err
	}
	if err := fill(ctx, m, w.Graph); err != nil {
		var p queue.Permanent
		if errors.As(err, &p) && strings.Contains(err.Error(), "has no") {
			return "", err
		}
	}
	return fmt.Sprintf("ComfyUI %s has every node that %s needs.", s.System.Version, m.Model), nil
}
