package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
)

type SetAction string

const (
	SetSchema SetAction = "schema" // the JSON Schema of a set
	SetCheck  SetAction = "check"
	SetFit    SetAction = "fit" // the set with small mistakes repaired
	SetStill  SetAction = "still"
	SetClip   SetAction = "clip"
)

type SetActor struct {
	Name   string   `json:"name"`
	Mark   string   `json:"mark"`
	Color  string   `json:"color"`
	Facing string   `json:"facing,omitempty"`
	Height float64  `json:"height,omitempty"`
	Path   []string `json:"path,omitempty"`
}

// SetRequest asks for a picture or a clip of a set. Camera is a name or a domain.SetCamera.
type SetRequest struct {
	Action SetAction       `json:"-"`
	Set    json.RawMessage `json:"set"`
	Camera any             `json:"camera,omitempty"`
	Width  int             `json:"width,omitempty"`
	Height int             `json:"height,omitempty"`
	Frames int             `json:"frames,omitempty"`
	Actors []SetActor      `json:"actors,omitempty"`
}

// Sets is the Blender service in the sets folder.
type Sets struct{}

func (Sets) Chat(context.Context, domain.Model, ChatRequest) (json.RawMessage, error) {
	return nil, ErrUnsupported
}

func (Sets) Media(context.Context, domain.Model, MediaRequest, string, Progress) (Blob, error) {
	return Blob{}, ErrUnsupported
}

func (Sets) Measure(context.Context, domain.Model, MeasureRequest) (Measurement, error) {
	return Measurement{}, ErrUnsupported
}

// Set returns the answer as it is. What is wrong with a set comes back as domain.BadInput.
func (Sets) Set(ctx context.Context, m domain.Model, r SetRequest) (b Blob, err error) {
	ctx, stop := context.WithTimeout(ctx, time.Duration(optFloat(m, "timeout_s", 900))*time.Second)
	defer stop()
	method, body := "GET", io.Reader(nil)
	if r.Action != SetSchema {
		j, err := json.Marshal(r)
		if err != nil {
			return b, err
		}
		method, body = "POST", bytes.NewReader(j)
	}
	req, err := http.NewRequestWithContext(ctx, method, m.BaseURL+"/"+string(r.Action), body)
	if err != nil {
		return
	}
	if err = authorize(req, m); err != nil {
		return
	}
	res, err := client.Do(req)
	if err != nil {
		return b, fmt.Errorf("reach %s: %w", m.Name, err)
	}
	defer res.Body.Close()
	if b.Data, err = io.ReadAll(io.LimitReader(res.Body, 1<<30)); err != nil {
		return
	}
	b.Mime, _, _ = strings.Cut(res.Header.Get("Content-Type"), ";")
	if res.StatusCode == http.StatusOK {
		return
	}
	var out struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(b.Data, &out) != nil || out.Error == "" {
		out.Error = res.Status
	}
	if res.StatusCode == http.StatusBadRequest {
		return Blob{}, domain.Bad("%s", out.Error)
	}
	return Blob{}, fmt.Errorf("%s answered: %s", m.Name, out.Error)
}

func (Sets) Test(ctx context.Context, m domain.Model) (string, error) {
	var out struct {
		OK      bool     `json:"ok"`
		Renders []string `json:"renders"`
	}
	if err := call(ctx, m, "GET", "/health", nil, &out); err != nil {
		return "", err
	}
	if !out.OK || len(out.Renders) == 0 {
		return "", errors.New("the server is up, but it isn't the sets service")
	}
	return "The service is ready. It renders: " + strings.Join(out.Renders, ", ") + ".", nil
}

func (OpenAI) Set(context.Context, domain.Model, SetRequest) (Blob, error) {
	return Blob{}, ErrUnsupported
}

func (ComfyUI) Set(context.Context, domain.Model, SetRequest) (Blob, error) {
	return Blob{}, ErrUnsupported
}

func (Checks) Set(context.Context, domain.Model, SetRequest) (Blob, error) {
	return Blob{}, ErrUnsupported
}

// practiceSet is what the practice model answers as the set builder.
const practiceSet = `{"room":{"width":4,"depth":3.5,"height":2.6,"wall_color":"#dfe3d6","floor_color":"#a98863","ceiling_color":"#f3f1ea"},
"openings":[{"name":"window","kind":"window","wall":"right","center":1.8,"bottom":0.9,"width":1.1,"height":1.2}],
"objects":[{"name":"table","shape":"table","at":[1.6,1.9,0],"size":[1.2,0.8,0.75],"color":"#b07b45"}],
"lights":[{"name":"lamp","kind":"lamp","at":[2,1.7,2.2],"color":"#ffe9c9","strength":1}],
"marks":[{"name":"by the window","at":[3.3,1.8],"look_at":[1.6,1.9],"pose":"stand"},{"name":"door","at":[0.6,0.6],"look_at":[2,2],"pose":"stand"}],
"cameras":[{"name":"wide","at":[1.5,-1.2,1.5],"look_at":[2.1,2.2,1.1],"lens":28},{"name":"window","at":[1,0.6,1.5],"look_at":[3.4,1.8,1.3],"lens":35}]}`

// Set checks little and returns the practice picture, also for a clip.
func (f Fake) Set(ctx context.Context, m domain.Model, r SetRequest) (Blob, error) {
	if r.Action == SetSchema {
		return Blob{Mime: "application/json", Data: []byte(`{"type":"object"}`)}, nil
	}
	c, err := (domain.ItemVersion{Set: r.Set}).SetCode()
	if err != nil {
		return Blob{}, domain.Bad("The set isn't valid JSON of the right shape: %v", err)
	}
	if len(c.Cameras) == 0 || len(c.Marks) == 0 {
		return Blob{}, domain.Bad("A set needs at least one camera and one mark.")
	}
	if r.Action == SetCheck {
		return Blob{Mime: "application/json", Data: []byte(`{"ok":true}`)}, nil
	}
	if r.Action == SetFit {
		return Blob{Mime: "application/json", Data: r.Set}, nil
	}
	return f.Media(ctx, m, MediaRequest{Prompt: fmt.Sprint(r.Camera, r.Actors), Width: r.Width, Height: r.Height}, "", nil)
}
