package handlers

import (
	"net/http"
	"strconv"
	"xprem/internal/services"
	"xprem/internal/store"
	"xprem/internal/types"
	"xprem/internal/validation"

	"github.com/gorilla/mux"
)

// BuildJobHandler serves the CLI side of server-side builds: `eoas build
// --remote` uploads the project, then follows the job by polling.
type BuildJobHandler struct {
	buildJobService *services.BuildJobService
	buildService    *services.BuildService
	cliAuthService  *services.CliAuthService
}

func NewBuildJobHandler(buildJobService *services.BuildJobService, buildService *services.BuildService, cliAuthService *services.CliAuthService) *BuildJobHandler {
	return &BuildJobHandler{buildJobService: buildJobService, buildService: buildService, cliAuthService: cliAuthService}
}

// BuildJobResponse is a job as the CLI and the dashboard receive it. Build is
// set once the job has produced one.
type BuildJobResponse struct {
	types.BuildJob
	Build *BuildResponse `json:"build,omitempty"`
}

func (h *BuildJobHandler) response(r *http.Request, job *types.BuildJob) BuildJobResponse {
	response := BuildJobResponse{BuildJob: *job}
	if job.BuildId != nil {
		// A build deleted since is simply absent.
		if build, err := h.buildService.GetBuild(r.Context(), job.AppId, *job.BuildId); err == nil {
			built := NewBuildResponse(*build)
			response.Build = &built
		}
	}
	return response
}

// CreateBuildJobHandler receives the project as a gzip-compressed tar archive
// in the request body; how to build it travels in the X-Build-Config header.
func (h *BuildJobHandler) CreateBuildJobHandler(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > services.MaxBuildSourceSize() {
		RenderBuildError(w, services.ErrBuildSourceTooLarge, "")
		return
	}
	cfg, err := services.ParseBuildJobConfig(r.Header.Get("X-Build-Config"))
	if err != nil {
		RenderBuildError(w, err, "")
		return
	}
	requestedBy := ""
	if credential := services.CliAuthFromContext(r.Context()); credential != nil {
		requestedBy = h.cliAuthService.KeyNameOf(r.Context(), *credential)
	}
	job, err := h.buildJobService.CreateBuildJob(r.Context(), services.CreateBuildJobParams{
		AppId:       mux.Vars(r)["APP_ID"],
		Channel:     mux.Vars(r)["BRANCH"],
		Config:      cfg,
		RequestedBy: requestedBy,
	}, r.Body)
	if err != nil {
		RenderBuildError(w, err, "An internal error occurred while queueing the build.")
		return
	}
	RenderJSON(w, http.StatusCreated, h.response(r, job))
}

// jobOfChannel resolves the job named by the route. The route is judged by its
// channel, so a job of another channel is answered as unknown.
func (h *BuildJobHandler) jobOfChannel(w http.ResponseWriter, r *http.Request) (*types.BuildJob, bool) {
	rawId := mux.Vars(r)["JOB_ID"]
	if err := validation.NumericID("jobId", rawId); err != nil {
		RenderError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	jobId, _ := strconv.ParseInt(rawId, 10, 64)
	job, err := h.buildJobService.GetBuildJob(r.Context(), mux.Vars(r)["APP_ID"], jobId)
	if err == nil && job.Channel != mux.Vars(r)["BRANCH"] {
		err = &store.ErrResourceNotFound{Resource: "build job", Identifier: rawId}
	}
	if err != nil {
		RenderBuildError(w, err, "An internal error occurred while fetching the build.")
		return nil, false
	}
	return job, true
}

func (h *BuildJobHandler) GetBuildJobHandler(w http.ResponseWriter, r *http.Request) {
	job, ok := h.jobOfChannel(w, r)
	if !ok {
		return
	}
	RenderJSON(w, http.StatusOK, h.response(r, job))
}

// GetBuildJobLogHandler returns the output from the character offset in
// ?from, along with the job's status, so a poller needs one request per tick.
func (h *BuildJobHandler) GetBuildJobLogHandler(w http.ResponseWriter, r *http.Request) {
	job, ok := h.jobOfChannel(w, r)
	if !ok {
		return
	}
	from, _ := strconv.Atoi(r.URL.Query().Get("from"))
	logChunk, err := h.buildJobService.GetBuildJobLog(r.Context(), job.AppId, job.Id, from)
	if err != nil {
		RenderBuildError(w, err, "An internal error occurred while reading the build log.")
		return
	}
	RenderJSON(w, http.StatusOK, logChunk)
}

func (h *BuildJobHandler) CancelBuildJobHandler(w http.ResponseWriter, r *http.Request) {
	job, ok := h.jobOfChannel(w, r)
	if !ok {
		return
	}
	canceled, err := h.buildJobService.CancelBuildJob(r.Context(), job.AppId, job.Id)
	if err != nil {
		RenderBuildError(w, err, "An internal error occurred while canceling the build.")
		return
	}
	RenderJSON(w, http.StatusOK, h.response(r, canceled))
}
