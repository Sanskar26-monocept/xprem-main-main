package handlers

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"
	"xprem/internal/services"
	"xprem/internal/store"
	"xprem/internal/types"
	"xprem/internal/validation"

	"github.com/gorilla/mux"
	qrcode "github.com/skip2/go-qrcode"
)

// apkContentType is what makes Android offer to install the file instead of
// saving it as an opaque blob.
const apkContentType = "application/vnd.android.package-archive"

type BuildHandler struct {
	buildService   *services.BuildService
	cliAuthService *services.CliAuthService
}

func NewBuildHandler(buildService *services.BuildService, cliAuthService *services.CliAuthService) *BuildHandler {
	return &BuildHandler{buildService: buildService, cliAuthService: cliAuthService}
}

// BuildResponse is a build as the CLI and the dashboard receive it: the stored
// record plus the two public links derived from its share token, whether
// those links have expired by the server's clock, and the file's SHA-256 in
// the hex form checksum tools print.
type BuildResponse struct {
	types.Build
	ShareURL    string `json:"shareUrl"`
	DownloadURL string `json:"downloadUrl"`
	Expired     bool   `json:"expired"`
	FileSha256  string `json:"fileSha256,omitempty"`
}

func NewBuildResponse(build types.Build) BuildResponse {
	response := BuildResponse{
		Build:       build,
		ShareURL:    services.BuildShareURL(build.ShareToken),
		DownloadURL: services.BuildDownloadURL(build.ShareToken),
		Expired:     build.IsExpired(time.Now()),
	}
	// The blob hash is the same digest, base64url-encoded to name the object.
	if digest, err := base64.RawURLEncoding.DecodeString(build.BlobHash); err == nil {
		response.FileSha256 = hex.EncodeToString(digest)
	}
	return response
}

// UploadBuildHandler receives the raw APK bytes as the request body; what the
// build is (channel, versions, message) travels in the query string so the
// body can be streamed straight to disk.
func (h *BuildHandler) UploadBuildHandler(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	platform, err := types.ParsePlatform(query.Get("platform"))
	if err != nil {
		RenderError(w, http.StatusBadRequest, "Invalid platform")
		return
	}
	if maxSize := services.MaxBuildSize(); r.ContentLength > maxSize {
		RenderError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("Build exceeds the maximum upload size of %d MB (BUILD_MAX_SIZE_MB)", maxSize>>20))
		return
	}

	details, err := parseBuildDetails(query)
	if err != nil {
		RenderError(w, http.StatusBadRequest, err.Error())
		return
	}

	uploadedBy := ""
	if credential := services.CliAuthFromContext(r.Context()); credential != nil {
		uploadedBy = h.cliAuthService.KeyNameOf(r.Context(), *credential)
	}
	build, err := h.buildService.UploadBuild(r.Context(), services.UploadBuildParams{
		AppId:          mux.Vars(r)["APP_ID"],
		Platform:       platform,
		Channel:        mux.Vars(r)["BRANCH"],
		RuntimeVersion: query.Get("runtimeVersion"),
		AppVersion:     query.Get("appVersion"),
		VersionCode:    query.Get("versionCode"),
		Message:        query.Get("message"),
		CommitHash:     query.Get("commitHash"),
		FileName:       query.Get("fileName"),
		UploadedBy:     uploadedBy,
		Details:        details,
	}, r.Body)
	if err != nil {
		RenderBuildError(w, err, "An internal error occurred while uploading the build.")
		return
	}
	log.Printf("📦 [BUILD] Stored %s build %d of app %s for channel %s (%d bytes)", build.Platform, build.Id, build.AppId, build.Channel, build.Size)
	RenderJSON(w, http.StatusCreated, NewBuildResponse(*build))
}

// parseBuildDetails reads how the build was made from the upload's query
// string. Every parameter is optional; a malformed one is refused rather than
// silently dropped.
func parseBuildDetails(query url.Values) (types.BuildDetails, error) {
	details := types.BuildDetails{
		BuildProfile: query.Get("buildProfile"),
		GitBranch:    query.Get("gitBranch"),
		SdkVersion:   query.Get("sdkVersion"),
		CliVersion:   query.Get("cliVersion"),
		BuildHost:    query.Get("buildHost"),
	}
	if raw := query.Get("gitDirty"); raw != "" {
		dirty, err := strconv.ParseBool(raw)
		if err != nil {
			return details, fmt.Errorf("Invalid gitDirty: %q is not true or false", raw)
		}
		details.GitDirty = &dirty
	}
	if raw := query.Get("buildDurationMs"); raw != "" {
		duration, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || duration < 0 {
			return details, fmt.Errorf("Invalid buildDurationMs: %q is not a number of milliseconds", raw)
		}
		details.BuildDurationMs = &duration
	}
	return details, nil
}

// maxProjectFilesBody bounds the JSON listing of a build's project files.
const maxProjectFilesBody = 8 << 20

// UploadBuildProjectFilesHandler attaches the list of files of the project a
// build was made from. The CLI sends it right after the upload, on the same
// channel, so the same API key rules apply.
func (h *BuildHandler) UploadBuildProjectFilesHandler(w http.ResponseWriter, r *http.Request) {
	rawId := mux.Vars(r)["BUILD_ID"]
	if err := validation.NumericID("buildId", rawId); err != nil {
		RenderError(w, http.StatusBadRequest, err.Error())
		return
	}
	buildId, _ := strconv.ParseInt(rawId, 10, 64)
	var body struct {
		Files []string `json:"files"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxProjectFilesBody)).Decode(&body); err != nil {
		RenderError(w, http.StatusBadRequest, "Invalid body: expected {\"files\": [\"path\", ...]}")
		return
	}
	err := h.buildService.SetBuildProjectFiles(r.Context(), mux.Vars(r)["APP_ID"], mux.Vars(r)["BRANCH"], buildId, body.Files)
	if err != nil {
		RenderBuildError(w, err, "An internal error occurred while storing the project files.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SharedBuildPageHandler renders the public install page of a share link.
func (h *BuildHandler) SharedBuildPageHandler(w http.ResponseWriter, r *http.Request) {
	setShareHeaders(w)
	build, err := h.buildService.GetSharedBuild(r.Context(), mux.Vars(r)["TOKEN"])
	if err != nil {
		status := http.StatusInternalServerError
		if isBuildNotFound(err) || errors.Is(err, store.ErrNotSupportedInStatelessMode) {
			status = http.StatusNotFound
		} else {
			log.Printf("⚠️  [BUILD] Share page lookup failed: %v", err)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_ = shareNotFoundTemplate.Execute(w, nil)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	data := sharePageData{
		Build:       build,
		Title:       buildTitle(build),
		Platform:    platformLabel(build.Platform),
		Size:        formatSize(build.Size),
		Uploaded:    formatShareTime(build.CreatedAt),
		Expires:     formatShareTime(build.ExpiresAt),
		DownloadURL: services.BuildDownloadURL(build.ShareToken),
	}
	if build.IsExpired(time.Now()) {
		// 410 rather than 404: the link was real, it has run out.
		w.WriteHeader(http.StatusGone)
		err = shareExpiredTemplate.Execute(w, data)
	} else {
		data.QRCode = shareQRCode(services.BuildShareURL(build.ShareToken))
		err = sharePageTemplate.Execute(w, data)
	}
	if err != nil {
		log.Printf("⚠️  [BUILD] Share page render failed: %v", err)
	}
}

// DownloadSharedBuildHandler streams the APK behind a share link. Range
// requests are honored when the storage hands back a seekable file (local
// bucket), so an interrupted download on a phone can resume.
func (h *BuildHandler) DownloadSharedBuildHandler(w http.ResponseWriter, r *http.Request) {
	setShareHeaders(w)
	build, err := h.buildService.GetSharedBuild(r.Context(), mux.Vars(r)["TOKEN"])
	if err != nil {
		if isBuildNotFound(err) || errors.Is(err, store.ErrNotSupportedInStatelessMode) {
			http.Error(w, "This link is invalid or has been revoked.", http.StatusNotFound)
			return
		}
		log.Printf("⚠️  [BUILD] Download lookup failed: %v", err)
		http.Error(w, "An internal error occurred.", http.StatusInternalServerError)
		return
	}
	if build.IsExpired(time.Now()) {
		http.Error(w, "This link has expired.", http.StatusGone)
		return
	}
	file, err := h.buildService.OpenBuildFile(r.Context(), build)
	if err != nil {
		log.Printf("⚠️  [BUILD] Could not open build %d of app %s: %v", build.Id, build.AppId, err)
		http.Error(w, "The build file is unavailable.", http.StatusNotFound)
		return
	}
	defer file.Reader.Close()

	w.Header().Set("Content-Type", apkContentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": build.FileName}))
	if seeker, ok := file.Reader.(io.ReadSeeker); ok {
		http.ServeContent(w, r, build.FileName, build.CreatedAt, seeker)
		return
	}
	w.Header().Set("Content-Length", strconv.FormatInt(build.Size, 10))
	if r.Method == http.MethodHead {
		return
	}
	if _, err := io.Copy(w, file.Reader); err != nil {
		log.Printf("⚠️  [BUILD] Download of build %d interrupted: %v", build.Id, err)
	}
}

// setShareHeaders keeps the token, which is the whole credential of a share
// link, out of referrers, caches and search indexes.
func setShareHeaders(w http.ResponseWriter) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:")
}

func isBuildNotFound(err error) bool {
	var notFound *store.ErrResourceNotFound
	return errors.As(err, &notFound)
}

// RenderBuildError maps the build service's errors to API responses shared by
// the CLI and dashboard routes.
func RenderBuildError(w http.ResponseWriter, err error, fallback string) {
	var valErr *validation.Error
	switch {
	case errors.As(err, &valErr):
		RenderError(w, http.StatusBadRequest, valErr.Error())
	case errors.Is(err, store.ErrProjectFilesRecorded):
		RenderError(w, http.StatusConflict, "This build's project files are already recorded.")
	case errors.Is(err, services.ErrBuildTooLarge):
		RenderError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("Build exceeds the maximum upload size of %d MB (BUILD_MAX_SIZE_MB)", services.MaxBuildSize()>>20))
	case errors.Is(err, services.ErrBuildSourceTooLarge):
		RenderError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("Project exceeds the maximum size of %d MB (BUILD_MAX_SOURCE_MB)", services.MaxBuildSourceSize()>>20))
	case errors.Is(err, services.ErrBuildServerDisabled):
		RenderError(w, http.StatusNotImplemented, err.Error())
	case errors.Is(err, store.ErrNotSupportedInStatelessMode):
		RenderError(w, http.StatusNotImplemented, "Builds require the database control plane (DB_URL).")
	case isBuildNotFound(err):
		RenderError(w, http.StatusNotFound, err.Error())
	default:
		log.Printf("⚠️  [BUILD] %v", err)
		RenderError(w, http.StatusInternalServerError, fallback)
	}
}

func buildTitle(build *types.Build) string {
	if build.AppName != "" {
		return build.AppName
	}
	return build.FileName
}

func platformLabel(platform types.Platform) string {
	if platform == types.PlatformIOS {
		return "iOS"
	}
	return "Android"
}

// shareQRCode encodes the install page's own address, for opening it on a
// phone from a computer. A data: URL, since the page's CSP allows no other
// image source; empty when encoding fails, which only drops the code.
func shareQRCode(shareURL string) template.URL {
	png, err := qrcode.Encode(shareURL, qrcode.Medium, 320)
	if err != nil {
		log.Printf("⚠️  [BUILD] QR code encoding failed: %v", err)
		return ""
	}
	return template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(png))
}

func formatShareTime(t time.Time) string {
	return t.UTC().Format("2 Jan 2006, 15:04 UTC")
}

func formatSize(size int64) string {
	const mb = 1 << 20
	if size >= mb {
		return fmt.Sprintf("%.1f MB", float64(size)/mb)
	}
	return fmt.Sprintf("%d KB", (size+1023)/1024)
}

type sharePageData struct {
	Build       *types.Build
	Title       string
	Platform    string
	Size        string
	Uploaded    string
	Expires     string
	DownloadURL string
	QRCode      template.URL
}

const shareStyles = `
:root { --bg:#f6f7f9; --card:#fff; --fg:#0f172a; --muted:#64748b; --border:#e2e8f0; --accent:#2563eb; --accent-fg:#fff; }
@media (prefers-color-scheme: dark) {
  :root { --bg:#0b0f17; --card:#111827; --fg:#e5e7eb; --muted:#94a3b8; --border:#1f2937; --accent:#3b82f6; --accent-fg:#fff; }
}
* { box-sizing:border-box; }
body { margin:0; min-height:100vh; display:flex; align-items:center; justify-content:center; padding:16px;
  background:var(--bg); color:var(--fg); font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif; }
.card { width:100%; max-width:440px; background:var(--card); border:1px solid var(--border); border-radius:16px; padding:28px; }
.badge { display:inline-block; font-size:12px; font-weight:600; letter-spacing:.02em; color:var(--muted);
  border:1px solid var(--border); border-radius:999px; padding:2px 10px; }
h1 { font-size:22px; margin:12px 0 4px; }
.sub { color:var(--muted); margin:0 0 20px; }
dl { display:grid; grid-template-columns:auto 1fr; gap:6px 16px; margin:0 0 24px; font-size:14px; }
dt { color:var(--muted); }
dd { margin:0; word-break:break-word; }
.btn { display:block; text-align:center; text-decoration:none; background:var(--accent); color:var(--accent-fg);
  font-weight:600; padding:14px; border-radius:10px; }
.hint { color:var(--muted); font-size:13px; margin:16px 0 0; }
.qr { display:flex; align-items:center; gap:16px; margin:20px 0 0; padding:16px; border:1px solid var(--border); border-radius:12px; }
.qr img { width:128px; height:128px; flex-shrink:0; background:#fff; padding:6px; border-radius:8px; image-rendering:pixelated; }
.qr p { margin:0; color:var(--muted); font-size:13px; }
.qr strong { display:block; color:var(--fg); font-size:14px; margin-bottom:4px; }
@media (pointer: coarse), (max-width: 520px) { .qr { display:none; } }
`

var sharePageTemplate = template.Must(template.New("share").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>Install {{.Title}}</title>
<style>` + shareStyles + `</style>
</head>
<body>
<main class="card">
  <span class="badge">{{.Platform}} · {{.Build.Channel}}</span>
  <h1>{{.Title}}</h1>
  <p class="sub">{{if .Build.Message}}{{.Build.Message}}{{else}}Release build{{end}}</p>
  <dl>
    {{if .Build.AppVersion}}<dt>Version</dt><dd>{{.Build.AppVersion}}{{if .Build.VersionCode}} ({{.Build.VersionCode}}){{end}}</dd>{{end}}
    {{if .Build.RuntimeVersion}}<dt>Runtime</dt><dd>{{.Build.RuntimeVersion}}</dd>{{end}}
    <dt>Size</dt><dd>{{.Size}}</dd>
    <dt>Uploaded</dt><dd>{{.Uploaded}}</dd>
    <dt>Link expires</dt><dd>{{.Expires}}</dd>
    {{if .Build.CommitHash}}<dt>Commit</dt><dd>{{printf "%.12s" .Build.CommitHash}}</dd>{{end}}
    <dt>File</dt><dd>{{.Build.FileName}}</dd>
  </dl>
  <a class="btn" href="{{.DownloadURL}}">Download APK</a>
  <p class="hint">Open this page on your Android device. After the download, tap the file to install it; you may need to allow installs from your browser under “Install unknown apps”.</p>
  {{if .QRCode}}<div class="qr">
    <img src="{{.QRCode}}" alt="QR code linking to this page">
    <p><strong>Scan with your phone</strong>Open the Camera app and point it at this code, then tap the link that appears to open this page on the device.</p>
  </div>{{end}}
</main>
</body>
</html>`))

var shareExpiredTemplate = template.Must(template.New("share-expired").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>Link expired</title>
<style>` + shareStyles + `</style>
</head>
<body>
<main class="card">
  <span class="badge">{{.Platform}} · {{.Build.Channel}}</span>
  <h1>Link expired</h1>
  <p class="sub">This install link for {{.Title}} expired on {{.Expires}}. Ask whoever shared it for a new build.</p>
</main>
</body>
</html>`))

var shareNotFoundTemplate = template.Must(template.New("share-not-found").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>Link unavailable</title>
<style>` + shareStyles + `</style>
</head>
<body>
<main class="card">
  <h1>Link unavailable</h1>
  <p class="sub">This install link is invalid or has been revoked. Ask whoever shared it for a new one.</p>
</main>
</body>
</html>`))
