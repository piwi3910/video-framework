package domain

import (
	"bytes"
	"encoding/json"
)

// SetCamera is a camera in a set. Points are in metres: x to the right, y to the back wall, z up.
type SetCamera struct {
	At     [3]float64   `json:"at"`
	LookAt [3]float64   `json:"look_at"`
	Lens   float64      `json:"lens"` // mm
	Move   *CameraPoint `json:"move,omitempty"`
}

// CameraPoint is where a moving camera ends.
type CameraPoint struct {
	At     [3]float64 `json:"at"`
	LookAt [3]float64 `json:"look_at"`
}

type StagedActor struct {
	ItemID string   `json:"item_id"`
	Mark   string   `json:"mark"`
	Facing string   `json:"facing"` // empty for the mark's own direction, camera, another actor's item id, or a name in the set
	Height float64  `json:"height,omitempty"`
	Path   []string `json:"path,omitempty"` // marks to walk to, for motion
}

// Staging places a shot in the set of its place.
type Staging struct {
	Camera       string        `json:"camera"` // a camera of the set, or empty with a custom camera
	CustomCamera *SetCamera    `json:"custom_camera,omitempty"`
	Actors       []StagedActor `json:"actors"`
	Motion       bool          `json:"motion"` // guide the render with a moving clip instead of a still
}

// SetCode is the part of a set that the studio itself reads. The sets service checks the rest.
type SetCode struct {
	Marks    []struct{ Name string }
	Cameras  []struct{ Name string }
	Openings []struct{ Name string }
	Objects  []struct{ Name string }
}

func (v ItemVersion) HasSet() bool {
	return len(v.Set) > 0 && !bytes.Equal(bytes.TrimSpace(v.Set), []byte("null"))
}

func (v ItemVersion) SetCode() (c SetCode, err error) { return c, json.Unmarshal(v.Set, &c) }
