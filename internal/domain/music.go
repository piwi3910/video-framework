package domain

import "time"

const (
	MusicWorking = "working"
	MusicDone    = "done"
	MusicError   = "error"
)

// Music is a track for one episode. Exports put the chosen one under the sound.
type Music struct {
	ID        string     `json:"id"`
	EpisodeID string     `json:"episode_id"`
	JobID     string     `json:"job_id"` // the job that renders it
	Number    int        `json:"number"`
	Status    string     `json:"status"` // follows the job
	Brief     string     `json:"brief"`
	Caption   string     `json:"caption"` // what the music model was asked for
	Seconds   float64    `json:"seconds"` // as asked until it is done
	Media     *AssetFile `json:"media"`
	Chosen    bool       `json:"chosen"`
	Error     string     `json:"error"`
	CreatedAt time.Time  `json:"created_at"`
}
