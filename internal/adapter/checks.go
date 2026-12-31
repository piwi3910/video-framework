package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
)

type MeasurePerson struct {
	Name  string
	Faces []Blob
	Voice *Blob
}

type MeasureLine struct {
	Person int    `json:"person"` // index in People
	Text   string `json:"text"`
}

// MeasureRequest is a finished take with what it should show and say. Lines are in shot order.
type MeasureRequest struct {
	Video    Blob
	People   []MeasurePerson
	Lines    []MeasureLine
	Language string
}

// Measurement holds the numbers and what the service made of them.
type Measurement struct {
	Measured map[string]any   `json:"measured"`
	Findings []domain.Finding `json:"findings"`
}

// Checks is the measuring service in the checks folder.
type Checks struct{}

func (Checks) Chat(context.Context, domain.Model, ChatRequest) (json.RawMessage, error) {
	return nil, ErrUnsupported
}

func (Checks) Media(context.Context, domain.Model, MediaRequest, string, Progress) (Blob, error) {
	return Blob{}, ErrUnsupported
}

func (Checks) Measure(ctx context.Context, m domain.Model, r MeasureRequest) (out Measurement, err error) {
	if !strings.HasPrefix(r.Video.Mime, "video/") { // the practice model makes a still
		return Measurement{Measured: map[string]any{}, Findings: []domain.Finding{{Code: "F-MEDIA", Severity: domain.SeverityWarn, Detail: "This take is a still picture, so nothing was measured."}}}, nil
	}
	ctx, stop := context.WithTimeout(ctx, time.Duration(optFloat(m, "timeout_s", 600))*time.Second)
	defer stop()
	type person struct {
		Name  string `json:"name"`
		Faces int    `json:"faces"`
		Voice bool   `json:"voice"`
	}
	people := []person{}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part := func(name string, b []byte) {
		f, e := w.CreateFormFile(name, name)
		if e == nil {
			_, e = f.Write(b)
		}
		err = errors.Join(err, e)
	}
	part("video", r.Video.Data)
	for i, p := range r.People {
		people = append(people, person{p.Name, len(p.Faces), p.Voice != nil})
		for n, f := range p.Faces {
			part(fmt.Sprintf("face_%d_%d", i, n), f.Data)
		}
		if p.Voice != nil {
			part(fmt.Sprintf("voice_%d", i), p.Voice.Data)
		}
	}
	if r.Lines == nil {
		r.Lines = []MeasureLine{}
	}
	spec, e := json.Marshal(map[string]any{"people": people, "lines": r.Lines, "language": r.Language})
	part("spec", spec)
	if err = errors.Join(err, e, w.Close()); err != nil {
		return
	}
	req, err := http.NewRequestWithContext(ctx, "POST", m.BaseURL+"/check", &body)
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	if err = send(req, m, &out); err != nil {
		return
	}
	if out.Measured == nil || out.Findings == nil {
		return out, fmt.Errorf("%s sent an answer without measurements", m.Name)
	}
	for _, f := range out.Findings {
		if f.Code == "" || (f.Severity != domain.SeverityFail && f.Severity != domain.SeverityWarn) {
			return out, fmt.Errorf("%s sent a finding with code %q and severity %q", m.Name, f.Code, f.Severity)
		}
	}
	return
}

// Phrase is a stretch of recorded speech and where the lips in the picture say it. Off means that the mouth stays
// closed and nothing near fits.
type Phrase struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	To    float64 `json:"to"`
	Off   bool    `json:"off"`
}

// Lips compares recorded lines with the mouths in a video. cuts are the times at which the picture changes.
func (Checks) Lips(ctx context.Context, m domain.Model, video, speech Blob, cuts []float64) ([]Phrase, error) {
	ctx, stop := context.WithTimeout(ctx, time.Duration(optFloat(m, "timeout_s", 600))*time.Second)
	defer stop()
	spec, err := json.Marshal(map[string]any{"cuts": cuts})
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for _, x := range []struct {
		name string
		data []byte
	}{{"video", video.Data}, {"speech", speech.Data}, {"spec", spec}} {
		f, e := w.CreateFormFile(x.name, x.name)
		if e == nil {
			_, e = f.Write(x.data)
		}
		err = errors.Join(err, e)
	}
	if err = errors.Join(err, w.Close()); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", m.BaseURL+"/lips", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	var out struct {
		Phrases []Phrase `json:"phrases"`
	}
	err = send(req, m, &out)
	return out.Phrases, err
}

// Face is where a face is at one moment of a video, in parts of the frame.
type Face struct {
	At float64 `json:"at"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
	W  float64 `json:"w"`
	H  float64 `json:"h"`
}

// Faces finds the faces in a video, four times a second.
func (Checks) Faces(ctx context.Context, m domain.Model, video Blob) ([]Face, error) {
	ctx, stop := context.WithTimeout(ctx, time.Duration(optFloat(m, "timeout_s", 600))*time.Second)
	defer stop()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	f, err := w.CreateFormFile("video", "video")
	if err == nil {
		_, err = f.Write(video.Data)
	}
	if err = errors.Join(err, w.Close()); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", m.BaseURL+"/faces", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	var out struct {
		Faces []Face `json:"faces"`
	}
	err = send(req, m, &out)
	return out.Faces, err
}

func (Checks) Test(ctx context.Context, m domain.Model) (string, error) {
	var out struct {
		OK     bool     `json:"ok"`
		Checks []string `json:"checks"`
	}
	if err := call(ctx, m, "GET", "/health", nil, &out); err != nil {
		return "", err
	}
	if !out.OK || len(out.Checks) == 0 {
		return "", errors.New("the server is up, but it isn't the checks service")
	}
	return "The service is ready. It measures " + strings.Join(out.Checks, ", ") + ".", nil
}
