package domain

import "time"

const (
	FinishWorking = "working"
	FinishDone    = "done"
	FinishStopped = "stopped"
)

// Finish is the studio finishing an episode by itself: it makes what is missing, checks it, and repairs what is wrong.
type Finish struct {
	EpisodeID string       `json:"episode_id"`
	Status    string       `json:"status"`
	Step      string       `json:"step"` // what it is doing now, for people
	Replace   bool         `json:"replace_approved"`
	Fixed     []FinishNote `json:"fixed"` // found and dealt with
	Open      []FinishNote `json:"open"`  // still wrong, and it gave up
	ExportID  string       `json:"export_id"`
	StartedAt time.Time    `json:"started_at"`
	UpdatedAt time.Time    `json:"updated_at"`
}

type FinishNote struct {
	ShotID string    `json:"shot_id"`
	Shot   string    `json:"shot"`
	Found  string    `json:"found"`
	Did    string    `json:"did"`
	At     time.Time `json:"at"`
}
