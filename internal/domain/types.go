// Package domain holds the types shared by every part of the studio.
// They mirror web/src/api/types.ts, which is the API contract.
package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type Project struct {
	ID          string    `json:"id"`
	Slug        string    `json:"slug"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Style       string    `json:"style"`
	Aspect      string    `json:"aspect"`
	Language    string    `json:"language"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

const (
	KindCharacter = "character"
	KindVoice     = "voice"
	KindOutfit    = "outfit"
	KindJewellery = "jewellery"
	KindProp      = "prop"
	KindPlace     = "place"
	KindStyle     = "style"
	KindSound     = "sound"
)

var Kinds = []string{KindCharacter, KindVoice, KindOutfit, KindJewellery, KindProp, KindPlace, KindStyle, KindSound}
var FileRoles = []string{"front", "side", "back", "full", "detail", "audio", "plate", "other"}

type AssetFile struct {
	ID     string `json:"id"`
	Role   string `json:"role"`
	Name   string `json:"name"`
	Mime   string `json:"mime"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	URL    string `json:"url"`
	Path   string `json:"-"` // relative to the data folder
}

type ItemVersion struct {
	ID          string          `json:"id"`
	ItemID      string          `json:"item_id"`
	Number      int             `json:"number"`
	Status      string          `json:"status"` // draft | approved
	Description string          `json:"description"`
	Rules       []string        `json:"rules"`
	Files       []AssetFile     `json:"files"`
	Note        string          `json:"note"`
	Set         json.RawMessage `json:"set"` // the 3D set of a place, see sets/schema.json
	CreatedAt   time.Time       `json:"created_at"`
}

type LibraryItem struct {
	ID           string       `json:"id"`
	ProjectID    string       `json:"project_id"`
	Kind         string       `json:"kind"`
	Name         string       `json:"name"`
	ParentID     *string      `json:"parent_id"`
	Latest       ItemVersion  `json:"latest"`
	Approved     *ItemVersion `json:"approved"`
	VersionCount int          `json:"version_count"`
	UsedByShots  int          `json:"used_by_shots"`
	CreatedAt    time.Time    `json:"created_at"`
}

type Episode struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Number    int    `json:"number"`
	Title     string `json:"title"`
	Synopsis  string `json:"synopsis"`
}

// Posting is what an episode needs to go online.
type Posting struct {
	EpisodeID   string     `json:"episode_id"`
	Titles      []string   `json:"titles"`
	Description string     `json:"description"`
	TikTok      string     `json:"tiktok"`
	Instagram   string     `json:"instagram"`
	Hashtags    []string   `json:"hashtags"`
	CoverText   string     `json:"cover_text"`
	Cover       *AssetFile `json:"cover"`
	Titled      *AssetFile `json:"titled"` // the cover with its words
	CreatedAt   time.Time  `json:"created_at"`
}

// Backup says how the second copy of everything is doing.
type Backup struct {
	On      bool       `json:"on"`
	Running bool       `json:"running"`
	At      *time.Time `json:"at"` // the last good one
	Files   int        `json:"files"`
	Bytes   int64      `json:"bytes"`
	Error   string     `json:"error"` // of the last try
}

type Scene struct {
	ID          string `json:"id"`
	EpisodeID   string `json:"episode_id"`
	Number      int    `json:"number"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type DialogueLine struct {
	SpeakerItemID string `json:"speaker_item_id"`
	Line          string `json:"line"`
	Manner        string `json:"manner"`
	Cut           int    `json:"cut,omitempty"` // in which cut it is said, from 1
}

// Cut is one camera position inside a shot. The model makes all cuts of a shot in one go, so faces, light and
// room stay the same across them.
type Cut struct {
	Seconds float64  `json:"seconds"` // longer when its lines need it
	Framing string   `json:"framing"`
	Camera  string   `json:"camera"`
	Action  string   `json:"action"`
	View    string   `json:"view,omitempty"` // a camera of the place's set that has a plate
	Seen    []string `json:"seen,omitempty"` // the item ids of the people in the picture; empty when nobody said
}

type ShotSpec struct {
	Action    string         `json:"action"`
	Framing   string         `json:"framing"`
	Camera    string         `json:"camera"`
	Dialogue  []DialogueLine `json:"dialogue"`
	Sound     string         `json:"sound"`
	DurationS float64        `json:"duration_s"`
	Staging   *Staging       `json:"staging,omitempty"`
	View      string         `json:"view,omitempty"` // like the view of a cut, for a shot without cuts
	Cuts      []Cut          `json:"cuts,omitempty"` // empty for one camera position. Action then sums the shot up
}

type ShotRef struct {
	ItemID        string `json:"item_id"`
	VersionID     string `json:"version_id"`
	ItemName      string `json:"item_name"`
	Kind          string `json:"kind"`
	VersionNumber int    `json:"version_number"`
	Outdated      bool   `json:"outdated"`
}

const (
	ShotDraft    = "draft"
	ShotWorking  = "working"
	ShotNeedsYou = "needs_you"
	ShotApproved = "approved"
)

type Shot struct {
	ID             string    `json:"id"`
	SceneID        string    `json:"scene_id"`
	EpisodeID      string    `json:"episode_id"`
	Number         int       `json:"number"`
	Title          string    `json:"title"`
	Spec           ShotSpec  `json:"spec"`
	Refs           []ShotRef `json:"refs"`
	Status         string    `json:"status"`
	ApprovedTakeID *string   `json:"approved_take_id"`
	LatestTake     *Take     `json:"latest_take"`
	TakeCount      int       `json:"take_count"`
}

const (
	SeverityFail = "fail"
	SeverityWarn = "warn"
)

type Finding struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Detail   string `json:"detail"`
	Source   string `json:"source"`
}

const (
	TakeGenerating = "generating"
	TakeReviewing  = "reviewing"
	TakePassed     = "passed"
	TakeRejected   = "rejected"
	TakeApproved   = "approved"
	TakeError      = "error"
)

// How much work goes into a take. A storyboard is one picture, a draft is a small clip.
const (
	QualityStoryboard = "storyboard"
	QualityDraft      = "draft"
	QualityFinal      = "final"
)

type Take struct {
	ID        string     `json:"id"`
	ShotID    string     `json:"shot_id"`
	Number    int        `json:"number"`
	Status    string     `json:"status"`
	Prompt    string     `json:"prompt"`
	Seed      int64      `json:"seed"`
	Change    string     `json:"change"`
	Media     *AssetFile `json:"media"`
	Findings  []Finding  `json:"findings"`
	CreatedAt time.Time  `json:"created_at"`
	Spec      ShotSpec   `json:"-"` // the spec this take used, which a repair may have changed
	Round     int        `json:"-"` // 1..MaxRounds within one run
	Quality   string     `json:"quality"`
	Sound     *AssetFile `json:"sound"`    // everything to be heard, voice included, that the picture follows
	Upscaled  *AssetFile `json:"upscaled"` // the media in full export size
	Voice     *AssetFile `json:"voice"`    // the spoken lines, exactly as long as the take
}

const (
	JobWaiting   = "waiting"
	JobReady     = "ready"
	JobRunning   = "running"
	JobPaused    = "paused"
	JobSucceeded = "succeeded"
	JobFailed    = "failed"
	JobCancelled = "cancelled"
)

var JobStatuses = []string{JobWaiting, JobReady, JobRunning, JobPaused, JobSucceeded, JobFailed, JobCancelled}

type Job struct {
	ID          string          `json:"id"`
	ProjectID   string          `json:"project_id"`
	ShotID      *string         `json:"shot_id"`
	TakeID      *string         `json:"take_id"`
	ItemID      *string         `json:"item_id"`
	Type        string          `json:"type"`
	Agent       *string         `json:"agent"`
	Title       string          `json:"title"`
	Status      string          `json:"status"`
	Priority    int             `json:"priority"`
	RunAfter    *time.Time      `json:"run_after"`
	Attempts    int             `json:"attempts"`
	MaxAttempts int             `json:"max_attempts"`
	DependsOn   []string        `json:"depends_on"`
	ModelID     *string         `json:"model_id"`
	ModelName   string          `json:"model_name"`
	PoolID      *string         `json:"pool_id"`
	Progress    float64         `json:"progress"`
	Error       string          `json:"error"`
	Input       json.RawMessage `json:"input"`
	Output      json.RawMessage `json:"output"`
	CreatedAt   time.Time       `json:"created_at"`
	StartedAt   *time.Time      `json:"started_at"`
	FinishedAt  *time.Time      `json:"finished_at"`
	ExternalID  string          `json:"-"` // id at the model server, to pick a render up after a restart
}

const (
	CapText   = "text"
	CapVision = "vision"
	CapImage  = "image"
	CapVideo  = "video"
	CapAudio  = "audio"

	CapMeasure = "measure"
	CapSet     = "set"
	CapMusic   = "music"
)

var Capabilities = []string{CapText, CapVision, CapImage, CapVideo, CapAudio, CapMeasure, CapSet, CapMusic}

type Pool struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Slots         int     `json:"slots"`
	Running       int     `json:"running"`
	LoadedModelID *string `json:"loaded_model_id"`
	Problem       string  `json:"problem"` // why it gets no jobs, empty when it works
}

type Model struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Adapter      string         `json:"adapter"` // openai | comfyui | checks | sets | fake
	BaseURL      string         `json:"base_url"`
	Model        string         `json:"model"`
	Capabilities []string       `json:"capabilities"`
	PoolID       string         `json:"pool_id"`
	Options      map[string]any `json:"options"`
	Enabled      bool           `json:"enabled"`
	Replicas     []Replica      `json:"replicas"` // further places the same model runs
}

type Replica struct {
	PoolID  string `json:"pool_id"`
	BaseURL string `json:"base_url"`
}

// Places lists everywhere the model runs, its own pool first.
func (m Model) Places() []Replica {
	return append([]Replica{{m.PoolID, m.BaseURL}}, m.Replicas...)
}

// At is the model as it runs in one pool.
func (m Model) At(poolID string) (Model, bool) {
	for _, r := range m.Places() {
		if r.PoolID == poolID {
			m.PoolID, m.BaseURL = r.PoolID, r.BaseURL
			return m, true
		}
	}
	return m, false
}

const (
	RoleWriter        = "writer"
	RoleCasting       = "casting"
	RoleRenderer      = "renderer"
	RoleReviewer      = "reviewer"
	RoleRuleChecker   = "rule_checker"
	RoleChecker       = "checker"
	RoleRepair        = "repair"
	RoleDrafter       = "drafter"
	RoleChat          = "chat"
	RoleVoice         = "voice"
	RoleSound         = "sound"
	RoleVoiceDesign   = "voice_designer"
	RoleUpscaler      = "upscaler"
	RoleSetBuilder    = "set_builder"
	RolePictureEditor = "picture_editor"
	RoleSetRenderer   = "set_renderer"
	RoleComposer      = "composer"
)

type Agent struct {
	Role         string  `json:"role"`
	Name         string  `json:"name"`
	Description  string  `json:"description"`
	Needs        string  `json:"needs"`
	ModelID      *string `json:"model_id"`
	Instructions string  `json:"instructions"`
	MaxAttempts  int     `json:"max_attempts"`
}

type AgentOverride struct {
	Role         string  `json:"role"`
	ModelID      *string `json:"model_id"`
	Instructions *string `json:"instructions"`
}

type QueueState struct {
	Paused bool           `json:"paused"`
	Counts map[string]int `json:"counts"`
	Pools  []Pool         `json:"pools"`
}

type Event struct {
	Type      string  `json:"type"`
	ID        string  `json:"id"`
	ProjectID *string `json:"project_id"`
}

var ErrNotFound = errors.New("not found")

// BadInput is the caller's mistake (400). Conflict is a valid request at the wrong time (409).
type BadInput struct{ Msg string }
type Conflict struct{ Msg string }

func (e BadInput) Error() string { return e.Msg }
func (e Conflict) Error() string { return e.Msg }

func Bad(f string, a ...any) error  { return BadInput{fmt.Sprintf(f, a...)} }
func Busy(f string, a ...any) error { return Conflict{fmt.Sprintf(f, a...)} }

// Opt is a PATCH field that can be left out, set to null, or set to a value.
type Opt[X any] struct {
	Set bool
	V   *X
}

func (o *Opt[X]) UnmarshalJSON(b []byte) error {
	o.Set = true
	return json.Unmarshal(b, &o.V)
}
