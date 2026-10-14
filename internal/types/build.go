package types

import "time"

// Build is one native binary (an Android APK today) uploaded by `eoas build`
// so it can be installed from a share link. BlobHash names the file's
// content-addressed object; ShareToken is the unguessable secret the public
// install link carries, and the only thing that link can be resolved by.
// Past ExpiresAt the link stops serving the file and the server's sweeper
// removes the stored file; the row stays so the build is still listed, and a
// snapshot of the archive's file listing stays so its detail page still reads.
type Build struct {
	Id             int64     `json:"id"`
	AppId          string    `json:"appId"`
	AppName        string    `json:"appName,omitempty"`
	Platform       Platform  `json:"platform"`
	Channel        string    `json:"channel"`
	RuntimeVersion string    `json:"runtimeVersion,omitempty"`
	AppVersion     string    `json:"appVersion,omitempty"`
	VersionCode    string    `json:"versionCode,omitempty"`
	Message        string    `json:"message,omitempty"`
	CommitHash     string    `json:"commitHash,omitempty"`
	FileName       string    `json:"fileName"`
	BlobHash       string    `json:"-"`
	Size           int64     `json:"size"`
	ShareToken     string    `json:"-"`
	UploadedBy     string    `json:"uploadedBy,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	ExpiresAt      time.Time `json:"expiresAt"`
	BuildDetails
}

// BuildDetails is how and where a build was made, as the uploading CLI
// reports it. Every field is optional: older CLIs send none of it.
type BuildDetails struct {
	// BuildProfile names the kind of binary ("release").
	BuildProfile string `json:"buildProfile,omitempty"`
	GitBranch    string `json:"gitBranch,omitempty"`
	// GitDirty is whether the working tree had uncommitted changes; nil when
	// the CLI could not tell.
	GitDirty   *bool  `json:"gitDirty,omitempty"`
	SdkVersion string `json:"sdkVersion,omitempty"`
	CliVersion string `json:"cliVersion,omitempty"`
	// BuildHost describes the machine that built the binary ("Windows x64").
	BuildHost string `json:"buildHost,omitempty"`
	// BuildDurationMs is how long the native build took; nil when the upload
	// did not build (--skip-build).
	BuildDurationMs *int64 `json:"buildDurationMs,omitempty"`
}

// BuildEntry is one file inside a build's archive.
type BuildEntry struct {
	Path           string `json:"path"`
	Size           uint64 `json:"size"`
	CompressedSize uint64 `json:"compressedSize"`
}

// IsExpired reports whether the build's share link has stopped working at now.
func (b Build) IsExpired(now time.Time) bool {
	return !now.Before(b.ExpiresAt)
}

// ExpiredBuild is what the sweeper needs to know about a build whose
// retention has run out and whose stored file is still to be removed.
type ExpiredBuild struct {
	Id       int64
	AppId    string
	BlobHash string
	Size     int64
}
