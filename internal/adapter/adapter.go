// Package adapter talks to model servers. Adding a new kind of server means adding one type here.
package adapter

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
)

type Blob struct {
	Mime  string
	Data  []byte
	Minor bool // a reference that may be sent smaller: clothes, a prop, a place, a second view
}

type ChatRequest struct {
	Role   string // the agent asking
	System string
	User   string
	Images []Blob
	Schema any // the JSON schema of the answer
	// CloseUp and Round only steer the practice model.
	CloseUp bool
	Round   int // which take of a run this is
	// MaxTokens limits the answer. 0 is the usual 4096.
	MaxTokens int
}

type MediaRequest struct {
	Kind          string // image, video, speech, sound, music or upscale
	Prompt        string
	Width, Height int
	Frames        int
	Seconds       float64 // of music
	Seed          int64
	Images        []Blob // reference pictures, in the order the prompt numbers them
	Audio         []Blob
	Videos        []Blob
	Speech        *Blob  // spoken lines for the lips to follow. The clip keeps this sound
	Voice         string // for speech: a description of the voice to invent
	Says          string // for speech: what the voice sample in Audio says
	Language      string
}

type Progress func(fraction float64, externalID string)

type Adapter interface {
	Chat(ctx context.Context, m domain.Model, r ChatRequest) (json.RawMessage, error)
	Media(ctx context.Context, m domain.Model, r MediaRequest, resume string, p Progress) (Blob, error)
	Measure(ctx context.Context, m domain.Model, r MeasureRequest) (Measurement, error)
	Set(ctx context.Context, m domain.Model, r SetRequest) (Blob, error)
	Test(ctx context.Context, m domain.Model) (string, error)
}

var ErrUnsupported = errors.New("this kind of model server can't do that")

func For(m domain.Model) (Adapter, error) {
	switch m.Adapter {
	case "openai":
		return OpenAI{}, nil
	case "comfyui":
		return ComfyUI{}, nil
	case "checks":
		return Checks{}, nil
	case "sets":
		return Sets{}, nil
	case "fake":
		return Fake{}, nil
	}
	return nil, fmt.Errorf("unknown adapter %q", m.Adapter)
}

func Valid(name string) bool { _, err := For(domain.Model{Adapter: name}); return err == nil }

var client = &http.Client{} // time limits come from the context: renders take minutes

func authorize(req *http.Request, m domain.Model) error {
	name, _ := m.Options["api_key_env"].(string)
	if name == "" {
		return nil
	}
	key := os.Getenv(name)
	if key == "" {
		return fmt.Errorf("environment variable %s is not set on the server", name)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	return nil
}

func call(ctx context.Context, m domain.Model, method, path string, body any, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, m.BaseURL+path, r)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return send(req, m, out)
}

func send(req *http.Request, m domain.Model, out any) error {
	if err := authorize(req, m); err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("reach %s: %w", m.Name, err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 2000))
		return fmt.Errorf("%s answered %s: %s", m.Name, res.Status, strings.TrimSpace(string(b)))
	}
	if b, ok := out.(*[]byte); ok {
		*b, err = io.ReadAll(io.LimitReader(res.Body, 1<<30))
		return err
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func optFloat(m domain.Model, k string, def float64) float64 {
	if v, ok := m.Options[k].(float64); ok {
		return v
	}
	return def
}

// OpenAI is any server with the OpenAI chat API, such as vLLM.
type OpenAI struct{}

func (OpenAI) Chat(ctx context.Context, m domain.Model, r ChatRequest) (json.RawMessage, error) {
	ctx, stop := context.WithTimeout(ctx, time.Duration(optFloat(m, "timeout_s", 300))*time.Second)
	defer stop()
	content := []map[string]any{}
	for i, b := range r.Images {
		content = append(content, map[string]any{"type": "text", "text": fmt.Sprintf("Frame %d", i+1)},
			map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:" + b.Mime + ";base64," + base64.StdEncoding.EncodeToString(b.Data)}})
	}
	content = append(content, map[string]any{"type": "text", "text": r.User})
	body := map[string]any{
		"model": m.Model, "temperature": 0, "max_tokens": cmp.Or(r.MaxTokens, 4096),
		"messages":        []map[string]any{{"role": "system", "content": r.System}, {"role": "user", "content": content}},
		"response_format": map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "answer", "strict": true, "schema": r.Schema}},
	}
	// options.request is merged in, for things like {"chat_template_kwargs": {"enable_thinking": false}}.
	if extra, ok := m.Options["request"].(map[string]any); ok {
		for k, v := range extra {
			body[k] = v
		}
	}
	var out struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := call(ctx, m, "POST", "/chat/completions", body, &out); err != nil {
		return nil, err
	}
	if len(out.Choices) == 0 {
		return nil, fmt.Errorf("%s sent no answer", m.Name)
	}
	if out.Choices[0].FinishReason == "length" {
		s := out.Choices[0].Message.Content
		return nil, fmt.Errorf("%s ran out of room before it finished its answer. It ended with: %s", m.Name, s[max(0, len(s)-200):])
	}
	return extractJSON(out.Choices[0].Message.Content)
}

// extractJSON accepts a bare object, or one inside a code fence or after some thinking.
func extractJSON(s string) (json.RawMessage, error) {
	if i := strings.LastIndex(s, "</think>"); i >= 0 {
		s = s[i+8:]
	}
	a, b := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if a < 0 || b < a || !json.Valid([]byte(s[a:b+1])) {
		return nil, fmt.Errorf("the answer is not valid JSON: %.200s", s)
	}
	return json.RawMessage(s[a : b+1]), nil
}

// Media only makes speech. The fields are those of Qwen3-TTS in vLLM-Omni.
func (OpenAI) Media(ctx context.Context, m domain.Model, r MediaRequest, _ string, _ Progress) (Blob, error) {
	if r.Kind != "speech" {
		return Blob{}, ErrUnsupported
	}
	ctx, stop := context.WithTimeout(ctx, time.Duration(optFloat(m, "timeout_s", 120))*time.Second)
	defer stop()
	body := map[string]any{"model": m.Model, "input": r.Prompt, "language": r.Language, "seed": r.Seed & 0x7fffffff, "response_format": "wav"}
	if r.Voice != "" {
		body["task_type"], body["instructions"] = "VoiceDesign", r.Voice
	} else if len(r.Audio) > 0 {
		body["task_type"] = "Base"
		body["ref_audio"] = "data:" + r.Audio[0].Mime + ";base64," + base64.StdEncoding.EncodeToString(r.Audio[0].Data)
		if r.Says != "" {
			body["ref_text"] = r.Says
		} else {
			body["x_vector_only_mode"] = true
		}
	}
	if extra, ok := m.Options["request"].(map[string]any); ok {
		for k, v := range extra {
			body[k] = v
		}
	}
	var b []byte
	if err := call(ctx, m, "POST", "/audio/speech", body, &b); err != nil {
		return Blob{}, err
	}
	if !bytes.HasPrefix(b, []byte("RIFF")) {
		return Blob{}, fmt.Errorf("%s did not send a WAV file: %.200s", m.Name, b)
	}
	return Blob{Mime: "audio/wav", Data: b}, nil
}

func (OpenAI) Measure(context.Context, domain.Model, MeasureRequest) (Measurement, error) {
	return Measurement{}, ErrUnsupported
}

func (OpenAI) Test(ctx context.Context, m domain.Model) (string, error) {
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := call(ctx, m, "GET", "/models", nil, &out); err != nil {
		return "", err
	}
	names := []string{}
	for _, d := range out.Data {
		if d.ID == m.Model {
			return "The server has " + m.Model + ".", nil
		}
		names = append(names, d.ID)
	}
	return "", fmt.Errorf("the server is up but has no model called %q. It has: %s", m.Model, strings.Join(names, ", "))
}
