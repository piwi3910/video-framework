package domain

import "time"

const (
	ExportWorking = "working"
	ExportDone    = "done"
	ExportError   = "error"
)

// ExportShot is one shot's place in the finished video.
type ExportShot struct {
	ShotID    string  `json:"shot_id"`
	TakeID    string  `json:"take_id"`
	Title     string  `json:"title"`
	StartS    float64 `json:"start_s"`
	DurationS float64 `json:"duration_s"`
}

// Export is one finished video of an episode. Its takes are fixed when it is queued.
type Export struct {
	ID                string       `json:"id"`
	EpisodeID         string       `json:"episode_id"`
	JobID             string       `json:"job_id"`
	Number            int          `json:"number"`
	Status            string       `json:"status"` // follows the job
	IncludeUnapproved bool         `json:"include_unapproved"`
	Shots             []ExportShot `json:"shots"`
	Missing           []string     `json:"missing"`     // titles of the shots that were left out
	Captions          bool         `json:"captions"`    // the spoken words are in the picture
	Uncaptioned       []string     `json:"uncaptioned"` // titles of the shots whose lines have no captions
	Subtitles         *AssetFile   `json:"subtitles"`   // the same words as an .srt file
	MusicID           string       `json:"music_id"`    // the track under the episode, or empty
	DurationS         float64      `json:"duration_s"`  // planned until the export is done
	Media             *AssetFile   `json:"media"`
	Error             string       `json:"error"`
	Outdated          bool         `json:"outdated"` // a new export would use other takes; only set up to the newest finished one
	CreatedAt         time.Time    `json:"created_at"`
}
