package infrastructure

import (
	"net/http"
	"xprem/ee/apikeyrestrictions"
	"xprem/internal/middleware"

	"github.com/gorilla/mux"
)

// registerPublishRoutes registers the publish flow called by the eoas CLI:
// request the upload URLs, push the files, seal the update, then rollback or
// republish. Each route declares which action it performs on its {BRANCH},
// which is what an API key's access rules are judged against.
func registerPublishRoutes(r *mux.Router, container *AppContainer) {
	appSubrouter := r.PathPrefix("/{APP_ID}").Subrouter()
	appSubrouter.Use(middleware.AppResolverMiddleware(container.AppRepo))

	publish := publishGroup{
		router:       appSubrouter,
		cliAuth:      container.CliAuthService,
		apiKeyAccess: container.ApiKeyAccessService,
	}

	publish.route(http.MethodPost, "/requestUploadUrl/{BRANCH}", container.UploadHandler.RequestUploadUrlHandler,
		apikeyrestrictions.ActionPublish)
	publish.route(http.MethodPost, "/markUpdateAsUploaded/{BRANCH}", container.UploadHandler.MarkUpdateAsUploadedHandler,
		apikeyrestrictions.ActionPublish)
	publish.route(http.MethodPost, "/rollback/{BRANCH}", container.RollbackHandler.HandleRollback,
		apikeyrestrictions.ActionRollback)
	publish.route(http.MethodPost, "/republish/{BRANCH}", container.RepublishHandler.HandleRepublish,
		apikeyrestrictions.ActionRollback)
	// `eoas build`: the native binary for the channel named by {BRANCH}, judged
	// like a publish to that branch.
	publish.route(http.MethodPost, "/uploadBuild/{BRANCH}", container.BuildHandler.UploadBuildHandler,
		apikeyrestrictions.ActionPublish)
	// The listing of the project the build was made from, sent right after it.
	publish.route(http.MethodPost, "/uploadBuild/{BRANCH}/{BUILD_ID}/projectFiles", container.BuildHandler.UploadBuildProjectFilesHandler,
		apikeyrestrictions.ActionPublish)

	// `eoas build --remote`: the server builds the project itself. Every route
	// names the channel the binary polls, so an API key's branch rules judge
	// each profile (preview, production, ...) separately.
	publish.route(http.MethodPost, "/buildJobs/{BRANCH}", container.BuildJobHandler.CreateBuildJobHandler,
		apikeyrestrictions.ActionPublish)
	publish.route(http.MethodGet, "/buildJobs/{BRANCH}/{JOB_ID}", container.BuildJobHandler.GetBuildJobHandler,
		apikeyrestrictions.ActionPublish)
	publish.route(http.MethodGet, "/buildJobs/{BRANCH}/{JOB_ID}/log", container.BuildJobHandler.GetBuildJobLogHandler,
		apikeyrestrictions.ActionPublish)
	publish.route(http.MethodPost, "/buildJobs/{BRANCH}/{JOB_ID}/cancel", container.BuildJobHandler.CancelBuildJobHandler,
		apikeyrestrictions.ActionPublish)

	// The local-bucket file upload names no branch in its path; the branch is
	// a claim of the signed token minted by the upload-url request above.
	publish.uploadTokenRoute(http.MethodPut, "/uploadLocalFile", container.UploadHandler.RequestUploadLocalFileHandler)
}
