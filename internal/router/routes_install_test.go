package infrastructure

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"xprem/internal/handlers"
	"xprem/internal/services"

	"github.com/gorilla/mux"
)

// TestInstallRoutesAreNotClaimedByThePublishPrefix pins the registration
// order: the publish routes sit under a /{APP_ID} prefix, whose app resolver
// would answer an /install link with a JSON "invalid app id" instead of the
// install page.
func TestInstallRoutesAreNotClaimedByThePublishPrefix(t *testing.T) {
	container := &AppContainer{
		// No repository: every token resolves to "not found", which is enough
		// to tell the install handler answered.
		BuildHandler: handlers.NewBuildHandler(services.NewBuildService(nil, nil), nil),
	}
	router := mux.NewRouter()
	registerInstallRoutes(router, container)
	router.PathPrefix("/{APP_ID}").Subrouter().HandleFunc("/{ANY}", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("%s reached the publish prefix", r.URL.Path)
	})

	for _, path := range []string{"/install/abc", "/install/abc/download"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", path, w.Code)
		}
		if got := w.Header().Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("%s: Referrer-Policy = %q; the token would leak to linked pages", path, got)
		}
	}

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/install/abc", nil))
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Errorf("unknown link answered %q, want the HTML page", w.Header().Get("Content-Type"))
	}
}
