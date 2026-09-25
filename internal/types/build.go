package types

import "time"

// Build is one native binary (an Android APK today) uploaded by `eoas build`
// so it can be installed from a share link. BlobHash names the file's
// content-addressed object; ShareToken is the unguessable secret the public
// install link carries, and the only thing that link can be resolved by.
// Past ExpiresAt the link stops serving the file; the row stays so the build
// is still listed.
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
}

// IsExpired reports whether the build's share link has stopped working at now.
func (b Build) IsExpired(now time.Time) bool {
	return !now.Before(b.ExpiresAt)
}
