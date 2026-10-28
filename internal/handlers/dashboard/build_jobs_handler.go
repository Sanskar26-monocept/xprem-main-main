package handlers

import (
	"net/http"
	"strconv"
	"xprem/internal/handlers"
	"xprem/internal/services"
	"xprem/internal/validation"

	"github.com/gorilla/mux"
)

// BuildJobsHandler lets the dashboard follow and cancel server-side builds.
type BuildJobsHandler struct {
	buildJobService *services.BuildJobService
	buildJobHandler *handlers.BuildJobHandler
}

func NewBuildJobsHandler(buildJobService *services.BuildJobService, buildJobHandler *handlers.BuildJobHandler) *BuildJobsHandler {
	return &BuildJobsHandler{buildJobService: buildJobService, buildJobHandler: buildJobHandler}
}

func (h *BuildJobsHandler) GetBuildJobsHandler(w http.ResponseWriter, r *http.Request) {
	jobs, err := h.buildJobService.ListBuildJobs(r.Context(), mux.Vars(r)["APP_ID"])
	if err != nil {
		handlers.RenderBuildError(w, err, "An internal error occurred while fetching server builds.")
		return
	}
	handlers.RenderJSON(w, http.StatusOK, jobs)
}

func (h *BuildJobsHandler) GetBuildJobLogHandler(w http.ResponseWriter, r *http.Request) {
	jobId, ok := parseJobId(w, r)
	if !ok {
		return
	}
	from, _ := strconv.Atoi(r.URL.Query().Get("from"))
	logChunk, err := h.buildJobService.GetBuildJobLog(r.Context(), mux.Vars(r)["APP_ID"], jobId, from)
	if err != nil {
		handlers.RenderBuildError(w, err, "An internal error occurred while reading the build log.")
		return
	}
	handlers.RenderJSON(w, http.StatusOK, logChunk)
}

func (h *BuildJobsHandler) CancelBuildJobHandler(w http.ResponseWriter, r *http.Request) {
	jobId, ok := parseJobId(w, r)
	if !ok {
		return
	}
	job, err := h.buildJobService.CancelBuildJob(r.Context(), mux.Vars(r)["APP_ID"], jobId)
	if err != nil {
		handlers.RenderBuildError(w, err, "An internal error occurred while canceling the build.")
		return
	}
	handlers.RenderJSON(w, http.StatusOK, job)
}

func parseJobId(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := mux.Vars(r)["JOB_ID"]
	if err := validation.NumericID("jobId", raw); err != nil {
		handlers.RenderError(w, http.StatusBadRequest, err.Error())
		return 0, false
	}
	id, _ := strconv.ParseInt(raw, 10, 64)
	return id, true
}
