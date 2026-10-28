package types

import "time"

// BuildJobStatus is where a server-side build is in its life.
type BuildJobStatus string

const (
	BuildJobQueued    BuildJobStatus = "queued"
	BuildJobRunning   BuildJobStatus = "running"
	BuildJobSucceeded BuildJobStatus = "succeeded"
	BuildJobFailed    BuildJobStatus = "failed"
	BuildJobCanceled  BuildJobStatus = "canceled"
)

// IsFinal reports whether the job will not change any more.
func (s BuildJobStatus) IsFinal() bool {
	return s == BuildJobSucceeded || s == BuildJobFailed || s == BuildJobCanceled
}

// BuildJobDetails is what the CLI reports about the project it uploaded; it is
// copied onto the build the job produces. Every field is optional.
type BuildJobDetails struct {
	Message    string `json:"message,omitempty"`
	CommitHash string `json:"commitHash,omitempty"`
	GitBranch  string `json:"gitBranch,omitempty"`
	// GitDirty is nil when the CLI could not tell.
	GitDirty   *bool  `json:"gitDirty,omitempty"`
	CliVersion string `json:"cliVersion,omitempty"`
	// ProjectFiles is the listing shown on the build's page.
	ProjectFiles []string `json:"-"`
}

// BuildJob is one build requested from the server. The project archive the
// CLI uploaded is internal (SourceHash); once the job finishes the server
// deletes it, and BuildId names the build the job produced.
type BuildJob struct {
	Id              int64             `json:"id"`
	AppId           string            `json:"appId"`
	Platform        Platform          `json:"platform"`
	Channel         string            `json:"channel"`
	Profile         string            `json:"profile"`
	Status          BuildJobStatus    `json:"status"`
	CancelRequested bool              `json:"cancelRequested"`
	SourceHash      string            `json:"-"`
	SourceSize      int64             `json:"sourceSize"`
	Env             map[string]string `json:"-"`
	GradleCommand   string            `json:"gradleCommand"`
	Details         BuildJobDetails   `json:"details"`
	Error           string            `json:"error,omitempty"`
	BuildId         *int64            `json:"buildId,omitempty"`
	RequestedBy     string            `json:"requestedBy,omitempty"`
	CreatedAt       time.Time         `json:"createdAt"`
	StartedAt       *time.Time        `json:"startedAt,omitempty"`
	FinishedAt      *time.Time        `json:"finishedAt,omitempty"`
}

// BuildJobLog is a slice of a job's output, read from a character offset.
type BuildJobLog struct {
	Chunk  string         `json:"log"`
	Length int            `json:"length"`
	Status BuildJobStatus `json:"status"`
}
