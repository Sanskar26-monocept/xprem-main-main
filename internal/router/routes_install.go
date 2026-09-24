package infrastructure

import (
	"net/http"

	"github.com/gorilla/mux"
)

// registerInstallRoutes registers the public side of a build's share link:
// the install page, and the APK it links to. No authentication; the
// unguessable token in the path is the whole credential, and deleting the
// build from the dashboard is what revokes it.
//
// Registered before the publish routes: their /{APP_ID} prefix would
// otherwise claim /install as an app id.
func registerInstallRoutes(r *mux.Router, container *AppContainer) {
	r.HandleFunc("/install/{TOKEN}", container.BuildHandler.SharedBuildPageHandler).Methods(http.MethodGet)
	r.HandleFunc("/install/{TOKEN}/download", container.BuildHandler.DownloadSharedBuildHandler).Methods(http.MethodGet, http.MethodHead)
}
