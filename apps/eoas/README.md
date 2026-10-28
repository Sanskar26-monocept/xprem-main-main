# EOAS

EOAS is a powerful helper package designed to simplify the setup and update publication process for the [xprem](https://github.com/mercuretechnologies/xprem) project.

## Quick Start

To get started with EOAS, check out the official documentation:
[EOAS Official Documentation](https://mercure-technologies.gitbook.io/xprem/eoas/overview)

## Learn More
For detailed information and to explore the core functionalities of xprem, visit the main repository:
[xprem on GitHub](https://github.com/mercuretechnologies/xprem)

## Native builds (APK)

`eoas build` makes an Android APK and publishes it as a share link under **Builds** in the dashboard.
Builds follow the profiles of `eas.json`, one per channel:

```json
{
  "build": {
    "base": { "android": { "buildType": "apk", "gradleCommand": ":app:assembleRelease" } },
    "preview": { "extends": "base", "channel": "preview", "env": { "APP_VARIANT": "preview" } },
    "production": { "extends": "base", "channel": "production" }
  }
}
```

The profile's `channel` is exported as `RELEASE_CHANNEL` and its `env` is exposed to the build, so a dynamic
`app.config.js` can bake the channel (`expo-channel-name`) into the APK. `--channel` overrides the profile's.

```bash
export EOO_TOKEN=...                           # API token from the dashboard
eoas build --profile preview                   # build on this machine, upload the APK
eoas build --profile preview --remote          # build on the server, from your local command
eoas build --profile production --remote --no-wait   # queue it and return
```

With `--remote` the CLI uploads the git-visible project (no `node_modules`, generated `android/` or ignored
files), then streams the server's log; Ctrl+C cancels the build. Each profile is its own job on its own channel,
so an API key restricted to `preview` cannot start a `production` build.

The server must opt in. Run the `Dockerfile.builder` image (JDK, Node, Android SDK) and set:

| Variable | Default | |
| --- | --- | --- |
| `BUILD_SERVER_ENABLED` | `false` | Accept `--remote` builds. A build runs the project's install scripts and Gradle plugins on the server, so enable it only for projects you trust. |
| `BUILD_CONCURRENCY` | `1` | Builds running at once. |
| `BUILD_TIMEOUT_MINUTES` | `30` | A longer build is stopped. |
| `BUILD_MAX_SOURCE_MB` | `256` | Largest compressed project upload. |
| `BUILD_WORK_DIR`, `BUILD_CACHE_DIR` | temp dir | Scratch space and the Gradle/npm caches. Mount a volume on the cache. |

Builds run with a minimal environment (the server's own secrets are not passed on). The APK is signed the way
the project's Gradle config signs release builds; with a default Expo prebuild that is the debug key, fine for
testers but not for the Play Store.

---

Feel free to contribute, raise issues, or share feedback to help us improve EOAS!

