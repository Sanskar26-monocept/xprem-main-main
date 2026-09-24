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

// DeleteBuildHandler deletes a build, which revokes its share link at once.
func (h *BuildsHandler) DeleteBuildHandler(w http.ResponseWriter, r *http.Request) {
	rawId := mux.Vars(r)["BUILD_ID"]
	if err := validation.NumericID("buildId", rawId); err != nil {
		handlers.RenderError(w, http.StatusBadRequest, err.Error())
		return
	}
	buildId, _ := strconv.ParseInt(rawId, 10, 64)
	if err := h.buildService.DeleteBuild(r.Context(), mux.Vars(r)["APP_ID"], buildId); err != nil {
		handlers.RenderBuildError(w, err, "An internal error occurred while deleting the build.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
