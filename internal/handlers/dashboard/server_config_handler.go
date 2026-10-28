package handlers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"xprem/config"
	"xprem/internal/bucket"
	"xprem/internal/cache"
	"xprem/internal/cdn"
	"xprem/internal/handlers"
	"xprem/internal/services"
	"xprem/internal/version"
)

// ServerConfigHandler serves the admin Settings page: the server's effective
// configuration, grouped the way an operator thinks about it, with what to
// fix, and a live check of the services the server depends on. Everything is
// read from the environment, so it is read-only; secrets are only ever
// reported as set or not set.
type ServerConfigHandler struct {
	ssoEnabled func(context.Context) bool
	probes     HealthProbes
}

// HealthProbes are the dependency checks the server can run. A nil probe is a
// service this server does not use (no database in stateless mode, no
// telemetry store without CLICKHOUSE_URL).
type HealthProbes struct {
	Database       func(context.Context) error
	TelemetryStore func(context.Context) error
}

func NewServerConfigHandler(ssoEnabled func(context.Context) bool, probes HealthProbes) *ServerConfigHandler {
	return &ServerConfigHandler{ssoEnabled: ssoEnabled, probes: probes}
}

// ConfigItem is one setting. Env names the variable that sets it, empty for a
// derived value. IsDefault is true when the variable is unset and Value is
// the server's fallback.
type ConfigItem struct {
	Label     string `json:"label"`
	Value     string `json:"value"`
	Env       string `json:"env,omitempty"`
	Kind      string `json:"kind"` // text | secret | toggle | url
	IsDefault bool   `json:"isDefault"`
	Hint      string `json:"hint,omitempty"`
	// Link is a dashboard path where the setting is managed instead.
	Link string `json:"link,omitempty"`
}

type ConfigGroup struct {
	Title string       `json:"title"`
	Items []ConfigItem `json:"items"`
}

type ConfigSection struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Groups      []ConfigGroup `json:"groups"`
}

type Recommendation struct {
	ID       string   `json:"id"`
	Severity string   `json:"severity"` // warning | info
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Env      []string `json:"env,omitempty"`
	Section  string   `json:"section"`
}

type ServerConfigResponse struct {
	Version         string           `json:"version"`
	Mode            string           `json:"mode"` // control-plane | stateless
	BaseURL         string           `json:"baseUrl"`
	GeneratedAt     time.Time        `json:"generatedAt"`
	Sections        []ConfigSection  `json:"sections"`
	Recommendations []Recommendation `json:"recommendations"`
}

func isSet(key string) bool { return os.Getenv(key) != "" }

func enabled(key string) bool {
	on, _ := strconv.ParseBool(config.GetEnv(key))
	return on
}

func onOff(on bool) string {
	if on {
		return "On"
	}
	return "Off"
}

func textItem(env, label, hint string) ConfigItem {
	value := config.GetEnv(env)
	if value == "" {
		value = "Not set"
	}
	return ConfigItem{Label: label, Value: value, Env: env, Kind: "text", IsDefault: !isSet(env), Hint: hint}
}

// textItemOr is textItem for a variable whose fallback lives in code rather
// than in config.DefaultEnvValues.
func textItemOr(env, label, fallback, hint string) ConfigItem {
	item := textItem(env, label, hint)
	if !isSet(env) {
		item.Value = fallback
	}
	return item
}

func secretItem(env, label, hint string) ConfigItem {
	value := "Not set"
	if isSet(env) {
		value = "Configured"
	}
	return ConfigItem{Label: label, Value: value, Env: env, Kind: "secret", Hint: hint}
}

func toggleItem(env, label string, on bool, hint string) ConfigItem {
	return ConfigItem{Label: label, Value: onOff(on), Env: env, Kind: "toggle", IsDefault: !isSet(env), Hint: hint}
}

func derivedItem(label, value, hint string) ConfigItem {
	return ConfigItem{Label: label, Value: value, Kind: "text", Hint: hint}
}

func urlItem(label, value, hint string) ConfigItem {
	return ConfigItem{Label: label, Value: value, Kind: "url", Hint: hint}
}

func storageLabel(t bucket.BucketType) string {
	switch t {
	case bucket.S3BucketType:
		return "Amazon S3"
	case bucket.GCSBucketType:
		return "Google Cloud Storage"
	case bucket.AzureBucketType:
		return "Azure Blob Storage"
	default:
		return "Local disk"
	}
}

func cdnLabel(t string) string {
	switch t {
	case "cloudfront":
		return "Amazon CloudFront"
	case "s3-direct":
		return "Amazon S3 (presigned URLs)"
	case "gcs-direct":
		return "Google Cloud Storage (signed URLs)"
	case "azure-direct":
		return "Azure Blob Storage (signed URLs)"
	case "generic":
		return "Custom CDN"
	default:
		return "None: this server serves assets itself"
	}
}

func cacheLabel(t cache.CacheType) string {
	switch t {
	case cache.RedisCacheType:
		return "Redis"
	case cache.RedisSentinelCacheType:
		return "Redis Sentinel"
	default:
		return "In-memory"
	}
}

// masterKeySource says where the key that encrypts signing keys at rest comes
// from, without revealing it.
func masterKeySource() string {
	switch {
	case isSet("AWSSM_DB_KEYS_MASTER_KEY_SECRET_ID"):
		return "AWS Secrets Manager"
	case isSet("DB_KEYS_MASTER_KEY_B64"):
		return "Environment variable"
	default:
		return "Not set"
	}
}

func isLocalHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasSuffix(host, ".localhost")
}

func (h *ServerConfigHandler) buildSections(dbMode bool) []ConfigSection {
	storage := bucket.ResolveBucketType()
	cdnType := cdn.ResolvedType()
	cacheType := cache.ResolveCacheType()
	base := strings.TrimRight(config.BaseURL(), "/")

	mode := "Stateless"
	modeHint := "A single app configured through environment variables."
	if dbMode {
		mode = "Control plane"
		modeHint = "Apps, branches, channels and users live in Postgres and are managed from this dashboard."
	}

	sections := []ConfigSection{{
		ID:          "general",
		Title:       "General",
		Description: "The server itself and the address devices and the CLI reach it on.",
		Groups: []ConfigGroup{
			{Title: "Server", Items: []ConfigItem{
				derivedItem("Version", version.Version, ""),
				{Label: "Mode", Value: mode, Env: "DB_URL", Kind: "text", Hint: modeHint},
				textItem("BASE_URL", "Base URL", "Public address of this server. Manifests, asset links and build share pages are built from it."),
				textItemOr("PORT", "Port", "3000", "Port the server listens on inside its host or container."),
			}},
			{Title: "Dashboard", Items: []ConfigItem{
				toggleItem("DASHBOARD_LANDING_PAGE", "Landing page at /", config.GetEnv("DASHBOARD_LANDING_PAGE") != "false", "The product page served at the server root. Set to false to bring back the root redirect."),
				toggleItem("DASHBOARD_ROOT_REDIRECT", "Redirect / to the dashboard", enabled("DASHBOARD_ROOT_REDIRECT"), "Only applies when the landing page is off."),
			}},
		},
	}}

	storageItems := []ConfigItem{
		{Label: "Provider", Value: storageLabel(storage), Env: "STORAGE_MODE", Kind: "text", IsDefault: !isSet("STORAGE_MODE"), Hint: "Where update bundles, assets and builds are stored."},
	}
	switch storage {
	case bucket.S3BucketType:
		storageItems = append(storageItems,
			textItem("S3_BUCKET_NAME", "Bucket", ""),
			textItem("AWS_REGION", "Region", ""),
			textItem("AWS_BASE_ENDPOINT", "Custom endpoint", "For S3-compatible storage such as MinIO or Cloudflare R2."),
			toggleItem("AWS_S3_FORCE_PATH_STYLE", "Path-style addressing", enabled("AWS_S3_FORCE_PATH_STYLE"), ""),
			textItem("S3_KEY_PREFIX", "Key prefix", ""),
			secretItem("AWS_ACCESS_KEY_ID", "Access key ID", "When not set, the AWS default credential chain (instance role, profile) is used."),
			secretItem("AWS_SECRET_ACCESS_KEY", "Secret access key", ""),
		)
	case bucket.GCSBucketType:
		storageItems = append(storageItems,
			textItem("GCS_BUCKET_NAME", "Bucket", ""),
			secretItem("GOOGLE_APPLICATION_CREDENTIALS_B64", "Service account credentials", "When not set, Application Default Credentials are used."),
		)
	case bucket.AzureBucketType:
		storageItems = append(storageItems,
			textItem("AZURE_BLOB_CONTAINER_NAME", "Container", ""),
			textItem("AZURE_STORAGE_ACCOUNT_NAME", "Storage account", ""),
			textItem("AZURE_BLOB_ENDPOINT", "Custom endpoint", ""),
			secretItem("AZURE_STORAGE_ACCOUNT_KEY", "Account key", ""),
		)
	default:
		storageItems = append(storageItems,
			textItem("LOCAL_BUCKET_BASE_PATH", "Path", "Directory on this server's disk. In a container it must be a mounted volume to survive a restart."),
		)
	}
	storageItems = append(storageItems, textItem("BUCKET_KEY_PREFIX", "Object prefix", "Prepended to every stored object, to share a bucket between servers."))

	cdnItems := []ConfigItem{
		{Label: "CDN", Value: cdnLabel(cdnType), Kind: "text", Hint: "Resolved from the storage provider and the CDN variables below."},
	}
	switch cdnType {
	case "cloudfront":
		cdnItems = append(cdnItems,
			textItem("CLOUDFRONT_DOMAIN", "CloudFront domain", ""),
			secretItem("CLOUDFRONT_KEY_PAIR_ID", "Key pair ID", ""),
			derivedItem("Signing key source", cloudfrontKeySource(), "Where the private key that signs CloudFront URLs is read from."),
		)
	case "generic":
		cdnItems = append(cdnItems, urlItem("CDN base URL", cdn.ResolveCDNBaseURL(), ""))
	}
	if storage == bucket.S3BucketType {
		cdnItems = append(cdnItems, toggleItem("DISABLE_S3_DIRECT_CDN", "Disable presigned S3 redirects", enabled("DISABLE_S3_DIRECT_CDN"), ""))
	}
	cdnItems = append(cdnItems,
		toggleItem("ENABLE_PREVENT_CDN_REDIRECTION_HEADER", "Allow clients to bypass the CDN", enabled("ENABLE_PREVENT_CDN_REDIRECTION_HEADER"), "Lets any client ask for an asset from this server instead of the CDN."),
	)

	diffingItems := []ConfigItem{
		toggleItem("BUNDLE_DIFFING", "Bundle diffing", config.IsBundleDiffingEnabled(), "Serves bsdiff patches between updates instead of full bundles."),
	}
	if config.IsBundleDiffingEnabled() {
		diffingItems = append(diffingItems,
			textItem("BUNDLE_DIFFING_MAX_BUNDLE_SIZE_MB", "Largest bundle diffed (MB)", ""),
			textItem("BUNDLE_DIFFING_PATCH_MAX_RATIO", "Largest patch kept (ratio of bundle)", "A patch is only served when it is smaller than this share of the gzipped bundle."),
			toggleItem("BUNDLE_DIFFING_CDN_REDIRECT", "Serve patches through the CDN", config.IsBundleDiffingCDNRedirect(), ""),
		)
	}

	cacheItems := []ConfigItem{
		{Label: "Backend", Value: cacheLabel(cacheType), Env: "CACHE_MODE", Kind: "text", IsDefault: !isSet("CACHE_MODE"), Hint: "Holds rate limits, locks and hot lookups."},
	}
	switch cacheType {
	case cache.RedisCacheType:
		cacheItems = append(cacheItems,
			textItemOr("REDIS_HOST", "Host", "localhost", ""),
			textItemOr("REDIS_PORT", "Port", "6379", ""),
		)
	case cache.RedisSentinelCacheType:
		cacheItems = append(cacheItems,
			textItem("REDIS_SENTINEL_ADDRS", "Sentinels", ""),
			textItem("REDIS_SENTINEL_MASTER_NAME", "Master name", ""),
		)
	}
	if cacheType != cache.LocalCacheType {
		cacheItems = append(cacheItems,
			toggleItem("REDIS_USE_TLS", "TLS", enabled("REDIS_USE_TLS"), ""),
			textItem("REDIS_USERNAME", "Username", ""),
			secretItem("REDIS_PASSWORD", "Password", ""),
			secretItem("REDIS_CA_CERT_B64", "CA certificate", ""),
		)
	}
	cacheItems = append(cacheItems, textItem("CACHE_KEY_PREFIX", "Key prefix", ""))

	sections = append(sections, ConfigSection{
		ID:          "delivery",
		Title:       "Update delivery",
		Description: "Where updates are stored and how devices download them.",
		Groups: []ConfigGroup{
			{Title: "Storage", Items: storageItems},
			{Title: "CDN", Items: cdnItems},
			{Title: "Bundle diffing", Items: diffingItems},
			{Title: "Cache", Items: cacheItems},
		},
	})

	if dbMode {
		sections = append(sections, ConfigSection{
			ID:          "builds",
			Title:       "Builds",
			Description: "Native binaries uploaded with eoas build and their share links.",
			Groups: []ConfigGroup{{Title: "Builds", Items: []ConfigItem{
				textItemOr("BUILD_RETENTION_DAYS", "Share link lifetime (days)", strconv.Itoa(int(services.BuildRetention().Hours()/24)), "How long after upload a build's install link keeps working."),
				textItemOr("BUILD_MAX_SIZE_MB", "Largest upload (MB)", strconv.FormatInt(services.MaxBuildSize()>>20, 10), ""),
			}}, {Title: "Server-side builds", Items: []ConfigItem{
				toggleItem("BUILD_SERVER_ENABLED", "Build on this server", services.BuildServerEnabled(), "Lets eoas build --remote compile projects here. Needs a JDK, Node and the Android SDK (see Dockerfile.builder); a build runs the project's own install scripts, so only enable it for projects you trust."),
				textItemOr("BUILD_CONCURRENCY", "Parallel builds", strconv.Itoa(services.BuildConcurrency()), "How many builds run at once; each needs several GB of memory."),
				textItemOr("BUILD_TIMEOUT_MINUTES", "Build timeout (minutes)", strconv.Itoa(int(services.BuildTimeout().Minutes())), "A build running longer is stopped."),
				textItemOr("BUILD_MAX_SOURCE_MB", "Largest project upload (MB)", strconv.FormatInt(services.MaxBuildSourceSize()>>20, 10), "The compressed project archive eoas build --remote sends."),
			}}},
		})

		telemetryItems := []ConfigItem{
			toggleItem("DISABLE_DEVICE_TELEMETRY", "Device telemetry", !config.IsDeviceTelemetryDisabled(), "Check-ins, device identity and launch metrics. When off, nothing is recorded about devices."),
			secretItem("CLICKHOUSE_URL", "Telemetry store (ClickHouse)", "Needed for the Metrics, Events and Logs pages."),
		}
		geoItems := []ConfigItem{
			textItem("MAXMIND_ACCOUNT_ID", "MaxMind account", ""),
			secretItem("MAXMIND_LICENSE_KEY", "MaxMind license key", "Resolves device countries and cities from IP addresses."),
			toggleItem("TRUST_GEOIP_HEADERS", "Trust location headers from the proxy", enabled("TRUST_GEOIP_HEADERS"), "Reads the location a CDN or proxy adds to each request, instead of looking up the IP."),
		}
		if enabled("TRUST_GEOIP_HEADERS") {
			geoItems = append(geoItems,
				textItem("GEOIP_HEADER_COUNTRY", "Country header", ""),
				textItem("GEOIP_HEADER_CITY", "City header", ""),
				textItem("GEOIP_HEADER_LATITUDE", "Latitude header", ""),
				textItem("GEOIP_HEADER_LONGITUDE", "Longitude header", ""),
			)
		}
		sections = append(sections, ConfigSection{
			ID:          "telemetry",
			Title:       "Telemetry",
			Description: "What the server records about devices, and what it reports about itself.",
			Groups: []ConfigGroup{
				{Title: "Devices", Items: telemetryItems},
				{Title: "Location", Items: geoItems},
				{Title: "Usage reporting", Items: []ConfigItem{
					toggleItem("DISABLE_TELEMETRY", "Anonymous usage ping", !config.IsServerTelemetryDisabled(), "An hourly ping with the instance id, version and configuration shape. No app or device data."),
				}},
			},
		})
	}

	ssoValue := "Off"
	if h.ssoEnabled != nil && h.ssoEnabled(context.Background()) {
		ssoValue = "On"
	}
	securityItems := []ConfigItem{
		secretItem("JWT_SECRET", "Session signing secret", "Signs dashboard sessions and upload links. Changing it signs everyone out."),
		textItemOr("KEYS_STORAGE_TYPE", "Key source", "Automatic", "Forces where keys are read from: aws-secrets-manager, environment or local."),
		textItem("ADMIN_EMAIL", "Admin email", ""),
		secretItem("ADMIN_PASSWORD", "Admin password", ""),
	}
	if dbMode {
		securityItems = append([]ConfigItem{
			{Label: "Single sign-on", Value: ssoValue, Kind: "text", Link: "/sso"},
			derivedItem("Signing key encryption", masterKeySource(), "Master key that encrypts the apps' code-signing keys in the database. Set with DB_KEYS_MASTER_KEY_B64 or AWSSM_DB_KEYS_MASTER_KEY_SECRET_ID."),
		}, securityItems...)
		securityItems[len(securityItems)-2].Hint = "Used once, to create the first admin account."
		securityItems[len(securityItems)-1].Hint = "Used once, to create the first admin account."
	} else {
		securityItems[len(securityItems)-1].Hint = "The only dashboard account in stateless mode. Changing it signs the admin out."
	}
	sections = append(sections, ConfigSection{
		ID:          "security",
		Title:       "Security",
		Description: "Sign-in, sessions and the keys that sign updates.",
		Groups:      []ConfigGroup{{Title: "Access", Items: securityItems}},
	})

	if dbMode {
		auditItems := []ConfigItem{
			textItem("AUDIT_LOG_RETENTION_DAYS", "Retention (days)", "Older events are purged from the database."),
			toggleItem("ARCHIVE_AUDIT_LOGS", "Archive to storage", enabled("ARCHIVE_AUDIT_LOGS"), "Periodically exports the log as NDJSON to a dedicated bucket."),
		}
		if enabled("ARCHIVE_AUDIT_LOGS") {
			auditItems = append(auditItems, textItem("AUDIT_LOGS_EXPORT_INTERVAL_SECONDS", "Export interval (seconds)", ""))
			switch storage {
			case bucket.S3BucketType:
				auditItems = append(auditItems, textItem("S3_BUCKET_AUDIT_LOGS_NAME", "Archive bucket", ""))
			case bucket.GCSBucketType:
				auditItems = append(auditItems, textItem("GCS_BUCKET_AUDIT_LOGS_NAME", "Archive bucket", ""))
			case bucket.AzureBucketType:
				auditItems = append(auditItems, textItem("AZURE_BLOB_AUDIT_LOGS_CONTAINER_NAME", "Archive container", ""))
			default:
				auditItems = append(auditItems, textItem("LOCAL_AUDIT_LOGS_BASE_PATH", "Archive path", ""))
			}
		}
		auditItems = append(auditItems, ConfigItem{Label: "Audit log", Value: "View events", Kind: "text", Link: "/audit-logs"})
		sections = append(sections, ConfigSection{
			ID:          "audit",
			Title:       "Audit log",
			Description: "How long the record of who changed what is kept, and where it is archived.",
			Groups:      []ConfigGroup{{Title: "Audit log", Items: auditItems}},
		})
	}

	operationsGroups := []ConfigGroup{}
	if dbMode {
		operationsGroups = append(operationsGroups, ConfigGroup{Title: "Database", Items: []ConfigItem{
			secretItem("DB_URL", "Connection string", ""),
			textItem("DB_MAX_CONNS", "Max connections", ""),
			textItem("DB_MIN_CONNS", "Min connections", ""),
			textItem("DB_MAX_CONN_LIFETIME", "Connection lifetime", ""),
			textItem("DB_MAX_CONN_IDLE_TIME", "Idle timeout", ""),
		}})
	}
	prometheus := enabled("PROMETHEUS_ENABLED")
	monitoringItems := []ConfigItem{
		toggleItem("PROMETHEUS_ENABLED", "Prometheus metrics", prometheus, ""),
		urlItem("Liveness", base+"/hc", "Returns 200 while the process is up."),
		urlItem("Readiness", base+"/ready", ""),
	}
	if prometheus {
		monitoringItems = append(monitoringItems, urlItem("Metrics", base+"/metrics", ""))
	}
	operationsGroups = append(operationsGroups, ConfigGroup{Title: "Monitoring", Items: monitoringItems})
	sections = append(sections, ConfigSection{
		ID:          "operations",
		Title:       "Operations",
		Description: "Database connections and the endpoints to monitor this server with.",
		Groups:      operationsGroups,
	})

	return sections
}

func cloudfrontKeySource() string {
	switch {
	case isSet("AWSSM_CLOUDFRONT_PRIVATE_KEY_SECRET_ID"):
		return "AWS Secrets Manager"
	case isSet("PRIVATE_CLOUDFRONT_KEY_B64"):
		return "Environment variable"
	case isSet("PRIVATE_CLOUDFRONT_KEY_PATH"):
		return "File on disk"
	default:
		return "Not set"
	}
}

// buildRecommendations lists what an operator should look at, most pressing
// first. Each names the variables that fix it.
func buildRecommendations(dbMode bool) []Recommendation {
	var warnings, infos []Recommendation

	if !isSet("BASE_URL") {
		warnings = append(warnings, Recommendation{
			ID: "base-url-unset", Severity: "warning", Section: "general", Env: []string{"BASE_URL"},
			Title:  "BASE_URL is not set",
			Detail: fmt.Sprintf("The server guessed %s. Manifests, asset links and share pages are built from it, so set it to the address devices actually reach.", config.BaseURL()),
		})
	} else if parsed, err := url.Parse(config.BaseURL()); err == nil && parsed.Scheme == "http" && !isLocalHost(parsed.Hostname()) {
		warnings = append(warnings, Recommendation{
			ID: "base-url-http", Severity: "warning", Section: "general", Env: []string{"BASE_URL"},
			Title:  "The server is reached over plain HTTP",
			Detail: "Sessions, API tokens and update bundles travel unencrypted. Put a TLS-terminating proxy or load balancer in front of the server and set BASE_URL to its https:// address.",
		})
	}

	if bucket.ResolveBucketType() == bucket.LocalBucketType {
		warnings = append(warnings, Recommendation{
			ID: "local-storage", Severity: "warning", Section: "delivery", Env: []string{"STORAGE_MODE", "LOCAL_BUCKET_BASE_PATH"},
			Title:  "Updates are stored on this server's disk",
			Detail: "If the container is recreated without a mounted volume, every published update and build is lost, and a second replica cannot see them. Use S3, Google Cloud Storage or Azure, or mount a persistent volume at the storage path.",
		})
	}

	if len(config.GetEnv("JWT_SECRET")) < 32 {
		warnings = append(warnings, Recommendation{
			ID: "short-jwt-secret", Severity: "warning", Section: "security", Env: []string{"JWT_SECRET"},
			Title:  "The session signing secret is short",
			Detail: "Use at least 32 random characters, for example the output of openssl rand -base64 48. Changing it signs everyone out.",
		})
	}

	if dbMode && masterKeySource() == "Not set" {
		warnings = append(warnings, Recommendation{
			ID: "no-master-key", Severity: "warning", Section: "security", Env: []string{"DB_KEYS_MASTER_KEY_B64", "AWSSM_DB_KEYS_MASTER_KEY_SECRET_ID"},
			Title:  "No master key for code-signing keys",
			Detail: "Code-signing keys stored in the database cannot be encrypted at rest without it.",
		})
	}

	if dbMode && cache.ResolveCacheType() == cache.LocalCacheType {
		infos = append(infos, Recommendation{
			ID: "local-cache", Severity: "info", Section: "delivery", Env: []string{"CACHE_MODE"},
			Title:  "The cache is in memory",
			Detail: "Fine for a single instance. Before running several replicas, switch to Redis so rate limits and locks are shared between them.",
		})
	}

	if cdn.ResolvedType() == "" {
		infos = append(infos, Recommendation{
			ID: "no-cdn", Severity: "info", Section: "delivery", Env: []string{"CDN_BASE_URL", "CLOUDFRONT_DOMAIN"},
			Title:  "Assets are served by this server",
			Detail: "Every device download goes through the server. A CDN in front of storage takes that load off it and brings assets closer to users.",
		})
	}

	if dbMode && !config.IsDeviceTelemetryDisabled() && config.GetClickHouseURL() == "" {
		infos = append(infos, Recommendation{
			ID: "no-telemetry-store", Severity: "info", Section: "telemetry", Env: []string{"CLICKHOUSE_URL"},
			Title:  "No telemetry store",
			Detail: "Device counts work from Postgres, but the Metrics, Events and Logs pages need ClickHouse.",
		})
	}

	if dbMode && isSet("ADMIN_PASSWORD") {
		infos = append(infos, Recommendation{
			ID: "admin-password-set", Severity: "info", Section: "security", Env: []string{"ADMIN_PASSWORD"},
			Title:  "ADMIN_PASSWORD is still in the environment",
			Detail: "On a control-plane server it is only used to create the first admin. Once that account exists you can remove it, so the password does not sit in your deployment config.",
		})
	}

	if enabled("TRUST_GEOIP_HEADERS") {
		infos = append(infos, Recommendation{
			ID: "trusted-geo-headers", Severity: "info", Section: "telemetry", Env: []string{"TRUST_GEOIP_HEADERS"},
			Title:  "Location headers are trusted",
			Detail: "Make sure the proxy in front of the server overwrites these headers, or any client can claim any location.",
		})
	}

	if enabled("ENABLE_PREVENT_CDN_REDIRECTION_HEADER") {
		infos = append(infos, Recommendation{
			ID: "cdn-bypass", Severity: "info", Section: "delivery", Env: []string{"ENABLE_PREVENT_CDN_REDIRECTION_HEADER"},
			Title:  "Clients can bypass the CDN",
			Detail: "Any client can ask this server for assets directly, which puts download load back on it.",
		})
	}

	if !enabled("PROMETHEUS_ENABLED") {
		infos = append(infos, Recommendation{
			ID: "no-prometheus", Severity: "info", Section: "operations", Env: []string{"PROMETHEUS_ENABLED"},
			Title:  "Prometheus metrics are off",
			Detail: "Turn them on to alert on request rates, latencies and errors.",
		})
	}

	return append(warnings, infos...)
}

func (h *ServerConfigHandler) GetServerConfigHandler(w http.ResponseWriter, r *http.Request) {
	dbMode := config.IsDBMode()
	mode := "stateless"
	if dbMode {
		mode = "control-plane"
	}
	handlers.RenderJSON(w, http.StatusOK, ServerConfigResponse{
		Version:         version.Version,
		Mode:            mode,
		BaseURL:         config.BaseURL(),
		GeneratedAt:     time.Now().UTC(),
		Sections:        h.buildSections(dbMode),
		Recommendations: buildRecommendations(dbMode),
	})
}

// HealthCheck is the result of probing one dependency.
type HealthCheck struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Status    string `json:"status"` // ok | failing | not_configured
	Detail    string `json:"detail"`
	LatencyMs int64  `json:"latencyMs"`
}

type HealthResponse struct {
	CheckedAt time.Time     `json:"checkedAt"`
	Checks    []HealthCheck `json:"checks"`
}

const healthProbeTimeout = 3 * time.Second

func probeCache(context.Context) error {
	suffix := make([]byte, 8)
	_, _ = rand.Read(suffix)
	key := "xprem:settings-health:" + hex.EncodeToString(suffix)
	ttl := 30
	c := cache.GetCache()
	if err := c.Set(key, "ok", &ttl); err != nil {
		return err
	}
	defer c.Delete(key)
	if c.Get(key) != "ok" {
		return errors.New("a value written to the cache could not be read back")
	}
	return nil
}

// probeStorage asks the bucket for an object that never exists: a read-only
// round trip that fails when the bucket is unreachable or the credentials are
// refused.
func probeStorage(ctx context.Context) error {
	if bucket.ResolveBucketType() == bucket.LocalBucketType {
		path := config.GetEnv("LOCAL_BUCKET_BASE_PATH")
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("storage path %s is not accessible: %w", path, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("storage path %s is not a directory", path)
		}
		return nil
	}
	_, err := bucket.GetBucket().BlobExists(ctx, "settings-health-check", strings.Repeat("0", 64))
	return err
}

func (h *ServerConfigHandler) GetHealthHandler(w http.ResponseWriter, r *http.Request) {
	type probe struct {
		id, label, okDetail string
		run                 func(context.Context) error
	}
	probes := []probe{
		{"database", "Database", "Postgres answered", h.probes.Database},
		{"cache", "Cache", cacheLabel(cache.ResolveCacheType()) + " read and write succeeded", probeCache},
		{"storage", "Storage", storageLabel(bucket.ResolveBucketType()) + " is reachable", probeStorage},
		{"telemetry", "Telemetry store", "ClickHouse answered", h.probes.TelemetryStore},
	}

	checks := make([]HealthCheck, len(probes))
	var wg sync.WaitGroup
	for i, p := range probes {
		checks[i] = HealthCheck{ID: p.id, Label: p.label}
		if p.run == nil {
			checks[i].Status = "not_configured"
			checks[i].Detail = "Not used by this server"
			continue
		}
		wg.Add(1)
		go func(i int, p probe) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(r.Context(), healthProbeTimeout)
			defer cancel()
			start := time.Now()
			err := p.run(ctx)
			checks[i].LatencyMs = time.Since(start).Milliseconds()
			if err != nil {
				checks[i].Status = "failing"
				checks[i].Detail = err.Error()
				if errors.Is(err, context.DeadlineExceeded) {
					checks[i].Detail = fmt.Sprintf("No answer within %s", healthProbeTimeout)
				}
				return
			}
			checks[i].Status = "ok"
			checks[i].Detail = p.okDetail
		}(i, p)
	}
	wg.Wait()

	handlers.RenderJSON(w, http.StatusOK, HealthResponse{CheckedAt: time.Now().UTC(), Checks: checks})
}
