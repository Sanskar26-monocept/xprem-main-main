package handlers

import (
	"net/http"
	"strconv"
	"xprem/internal/handlers"
	"xprem/internal/services"
	"xprem/internal/validation"

	"github.com/gorilla/mux"
)

type BuildsHandler struct {
	buildService *services.BuildService
}

func NewBuildsHandler(buildService *services.BuildService) *BuildsHandler {
	return &BuildsHandler{buildService: buildService}
}

func (h *BuildsHandler) GetBuildsHandler(w http.ResponseWriter, r *http.Request) {
	builds, err := h.buildService.ListBuilds(r.Context(), mux.Vars(r)["APP_ID"])
	if err != nil {
		handlers.RenderBuildError(w, err, "An internal error occurred while fetching builds.")
		return
	}
	response := make([]handlers.BuildResponse, len(builds))
	for i, build := range builds {
		response[i] = handlers.NewBuildResponse(build)
	}
	handlers.RenderJSON(w, http.StatusOK, response)
}

func (h *BuildsHandler) GetBuildHandler(w http.ResponseWriter, r *http.Request) {
	buildId, ok := parseBuildId(w, r)
	if !ok {
		return
	}
	build, err := h.buildService.GetBuild(r.Context(), mux.Vars(r)["APP_ID"], buildId)
	if err != nil {
		handlers.RenderBuildError(w, err, "An internal error occurred while fetching the build.")
		return
	}
	handlers.RenderJSON(w, http.StatusOK, handlers.NewBuildResponse(*build))
}

// GetBuildContentsHandler lists the files inside a build's archive.
func (h *BuildsHandler) GetBuildContentsHandler(w http.ResponseWriter, r *http.Request) {
	buildId, ok := parseBuildId(w, r)
	if !ok {
		return
	}
	entries, err := h.buildService.GetBuildContents(r.Context(), mux.Vars(r)["APP_ID"], buildId)
	if err != nil {
		handlers.RenderBuildError(w, err, "An internal error occurred while reading the build.")
		return
	}
	handlers.RenderJSON(w, http.StatusOK, entries)
}

// GetBuildProjectFilesHandler returns the files of the project a build was
// made from; files is null when the build's CLI never sent them.
func (h *BuildsHandler) GetBuildProjectFilesHandler(w http.ResponseWriter, r *http.Request) {
	buildId, ok := parseBuildId(w, r)
	if !ok {
		return
	}
	files, err := h.buildService.GetBuildProjectFiles(r.Context(), mux.Vars(r)["APP_ID"], buildId)
	if err != nil {
		handlers.RenderBuildError(w, err, "An internal error occurred while fetching the project files.")
		return
	}
	handlers.RenderJSON(w, http.StatusOK, map[string][]string{"files": files})
}

func parseBuildId(w http.ResponseWriter, r *http.Request) (int64, bool) {
	rawId := mux.Vars(r)["BUILD_ID"]
	if err := validation.NumericID("buildId", rawId); err != nil {
		handlers.RenderError(w, http.StatusBadRequest, err.Error())
		return 0, false
	}
	buildId, _ := strconv.ParseInt(rawId, 10, 64)
	return buildId, true
}

// DeleteBuildHandler deletes a build, which revokes its share link at once.
func (h *BuildsHandler) DeleteBuildHandler(w http.ResponseWriter, r *http.Request) {
	buildId, ok := parseBuildId(w, r)
	if !ok {
		return
	}
	if err := h.buildService.DeleteBuild(r.Context(), mux.Vars(r)["APP_ID"], buildId); err != nil {
		handlers.RenderBuildError(w, err, "An internal error occurred while deleting the build.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
