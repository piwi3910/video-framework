package domain

import "time"

// What a conversation is about.
const (
	TargetEpisode = "episode"
	TargetShot    = "shot"
	TargetItem    = "item"
)

const (
	MessageThinking = "thinking"
	MessageDone     = "done"
	MessageProposed = "proposed"
	MessageApplied  = "applied"
	MessageError    = "error"
)

// Mark is what the user drew on a picture. The box is in thousandths of its width and height.
type Mark struct {
	Shape string `json:"shape"`
	Box   [4]int `json:"box"`
}

// Change is one thing an agent wants to do. Nothing happens until the user applies it.
type Change struct {
	Op     string `json:"op"`
	Label  string `json:"label"`
	Before string `json:"before"`
	After  string `json:"after"`

	ShotID  string         `json:"shot_id,omitempty"`
	SceneID string         `json:"scene_id,omitempty"`
	ItemID  string         `json:"item_id,omitempty"`
	Field   string         `json:"field,omitempty"`
	Value   string         `json:"value,omitempty"`
	Title   string         `json:"title,omitempty"`
	Quality string         `json:"quality,omitempty"`
	Role    string         `json:"role,omitempty"`
	Place   int            `json:"place,omitempty"` // the number a new shot gets
	Spec    *ShotSpec      `json:"spec,omitempty"`
	Lines   []DialogueLine `json:"lines,omitempty"`
	ItemIDs []string       `json:"item_ids,omitempty"`
	Rules   []string       `json:"rules,omitempty"`
}

type Message struct {
	ID        string     `json:"id"`
	ProjectID string     `json:"project_id"`
	Agent     string     `json:"agent"`
	Target    string     `json:"target"`
	TargetID  string     `json:"target_id"`
	Author    string     `json:"author"` // you or agent
	Text      string     `json:"text"`
	Picture   *AssetFile `json:"-"`      // the clean frame, for the model
	Marked    *AssetFile `json:"marked"` // the same with the user's marks
	Marks     []Mark     `json:"marks"`
	Changes   []Change   `json:"changes"`
	State     string     `json:"state"`
	Error     string     `json:"error"`
	JobID     *string    `json:"job_id"`
	CreatedAt time.Time  `json:"created_at"`
}
