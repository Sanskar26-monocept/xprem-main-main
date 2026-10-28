package services

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"xprem/internal/types"
)

const (
	// Bounds of the unpacked project: generous for an app, a wall against an
	// archive bomb.
	maxSourceFiles        = 200_000
	maxSourceUnpackedSize = 2 << 30
	logFlushInterval      = time.Second
)

// buildFailure is an error whose message is meant for the build's owner and
// goes into the job record as is.
type buildFailure struct{ message string }

func (e *buildFailure) Error() string { return e.message }

func failf(format string, args ...any) error {
	return &buildFailure{message: fmt.Sprintf(format, args...)}
}

// runBuildJob executes one queued job to its end and records the outcome. It
// never returns an error: a failed build is a finished job, not a failed
// queue entry.
func (s *BuildJobService) runBuildJob(ctx context.Context, jobId int64) {
	job, err := s.repo.GetBuildJobForRun(ctx, jobId)
	if err != nil {
		log.Printf("⚠️  [BUILD] Server build %d could not be loaded: %v", jobId, err)
		return
	}
	started, err := s.repo.StartBuildJob(ctx, jobId)
	if err != nil {
		log.Printf("⚠️  [BUILD] Server build %d could not be started: %v", jobId, err)
		return
	}
	if !started {
		// Canceled while it waited.
		return
	}
	defer s.releaseSource(ctx, job.AppId, job.SourceHash, jobId)

	runCtx, cancelRun := context.WithTimeout(ctx, BuildTimeout())
	defer cancelRun()
	sink := newBuildLogSink(s.repo, jobId)
	canceled := sink.start(runCtx, cancelRun)

	buildId, runErr := s.executeBuild(runCtx, job, sink)
	sink.stop()

	switch {
	case runErr == nil:
		s.finish(jobId, types.BuildJobSucceeded, "", &buildId)
		log.Printf("✅ [BUILD] Server build %d of app %s produced build %d", jobId, job.AppId, buildId)
	case canceled():
		s.finish(jobId, types.BuildJobCanceled, "Canceled.", nil)
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		s.finish(jobId, types.BuildJobFailed, fmt.Sprintf("The build ran longer than %s and was stopped (BUILD_TIMEOUT_MINUTES).", BuildTimeout()), nil)
	default:
		var failure *buildFailure
		message := "An internal error occurred while building."
		if errors.As(runErr, &failure) {
			message = failure.message
		} else {
			log.Printf("⚠️  [BUILD] Server build %d failed: %v", jobId, runErr)
		}
		s.finish(jobId, types.BuildJobFailed, message, nil)
	}
}

func (s *BuildJobService) executeBuild(ctx context.Context, job *types.BuildJob, out *buildLogSink) (int64, error) {
	buildStart := time.Now()
	if err := os.MkdirAll(buildWorkRoot(), 0o755); err != nil {
		return 0, err
	}
	workDir, err := os.MkdirTemp(buildWorkRoot(), fmt.Sprintf("job-%d-", job.Id))
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(workDir)
	projectDir := filepath.Join(workDir, "project")
	homeDir := filepath.Join(workDir, "home")
	for _, dir := range []string{projectDir, homeDir, filepath.Join(buildCacheDir(), "gradle"), filepath.Join(buildCacheDir(), "npm")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return 0, err
		}
	}

	fmt.Fprintf(out, "==> Build %d: profile %q, channel %q, task %s\n", job.Id, job.Profile, job.Channel, job.GradleCommand)

	fmt.Fprintln(out, "==> Unpacking the project")
	file, err := s.bucket.GetBlob(ctx, job.AppId, job.SourceHash)
	if err != nil || file == nil {
		return 0, failf("The uploaded project is no longer available on the server.")
	}
	files, err := extractProjectArchive(file.Reader, projectDir)
	file.Reader.Close()
	if err != nil {
		return 0, err
	}
	fmt.Fprintf(out, "    %d files\n", len(files))

	env := buildEnvironment(job, homeDir)
	if _, err := os.Stat(filepath.Join(projectDir, "package.json")); err != nil {
		return 0, failf("package.json was not found at the root of the uploaded project.")
	}

	fmt.Fprintln(out, "==> Installing dependencies")
	if err := runInstall(ctx, projectDir, env, out); err != nil {
		return 0, err
	}

	expoBin := filepath.Join(projectDir, "node_modules", ".bin", "expo")
	if _, err := os.Stat(expoBin); err != nil {
		return 0, failf("Expo is not installed in the project: add it to dependencies.")
	}
	resolved := resolveExpoConfig(ctx, projectDir, env, expoBin)

	androidDir := filepath.Join(projectDir, "android")
	if _, err := os.Stat(androidDir); err != nil {
		fmt.Fprintln(out, "==> Generating the native project (expo prebuild)")
		if err := runCommand(ctx, projectDir, env, out, expoBin, "prebuild", "--platform", "android", "--no-install"); err != nil {
			return 0, failf("expo prebuild failed: %v", err)
		}
	}

	fmt.Fprintf(out, "==> Building the APK (gradlew %s), this can take a few minutes\n", job.GradleCommand)
	gradlew := filepath.Join(androidDir, "gradlew")
	if err := os.Chmod(gradlew, 0o755); err != nil {
		return 0, failf("android/gradlew was not found: the native project is incomplete.")
	}
	if err := runCommand(ctx, androidDir, env, out, gradlew, job.GradleCommand, "--no-daemon", "--console=plain"); err != nil {
		return 0, failf("Gradle build failed: %v", err)
	}
	apkPath, err := findBuiltAPK(androidDir)
	if err != nil {
		return 0, failf("The build finished but produced no APK under android/app/build/outputs/apk.")
	}

	fmt.Fprintln(out, "==> Storing the build")
	apk, err := os.Open(apkPath)
	if err != nil {
		return 0, err
	}
	defer apk.Close()
	dirty := job.Details.GitDirty
	build, err := s.buildService.UploadBuild(ctx, UploadBuildParams{
		AppId:          job.AppId,
		Platform:       types.PlatformAndroid,
		Channel:        job.Channel,
		RuntimeVersion: resolved.RuntimeVersion,
		AppVersion:     resolved.Version,
		VersionCode:    resolved.VersionCode,
		Message:        job.Details.Message,
		CommitHash:     job.Details.CommitHash,
		FileName:       filepath.Base(apkPath),
		UploadedBy:     job.RequestedBy,
		Details: types.BuildDetails{
			BuildProfile:    job.Profile,
			GitBranch:       job.Details.GitBranch,
			GitDirty:        dirty,
			SdkVersion:      resolved.SdkVersion,
			CliVersion:      job.Details.CliVersion,
			BuildHost:       "Server " + runtime.GOOS + "/" + runtime.GOARCH,
			BuildDurationMs: func() *int64 { ms := time.Since(buildStart).Milliseconds(); return &ms }(),
		},
	}, apk)
	if err != nil {
		return 0, failf("The APK could not be stored: %v", err)
	}
	// The listing is a nicety: a failure to record it never costs the build.
	if err := s.buildService.SetBuildProjectFiles(ctx, job.AppId, job.Channel, build.Id, files); err != nil {
		fmt.Fprintf(out, "    (project files not listed: %v)\n", err)
	}
	fmt.Fprintf(out, "==> Done: build %d, %d MB\n", build.Id, build.Size>>20)
	return build.Id, nil
}

// extractProjectArchive unpacks a gzip-compressed tar into dir and returns the
// regular files it held, sorted. Anything that could write outside dir is
// refused, and only files and directories are created: links are skipped.
func extractProjectArchive(r io.Reader, dir string) ([]string, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, failf("The uploaded project is not a gzip-compressed tar archive.")
	}
	defer gz.Close()
	archive := tar.NewReader(gz)

	var (
		files    []string
		total    int64
		root     = filepath.Clean(dir)
		rootWith = root + string(os.PathSeparator)
	)
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, failf("The uploaded project archive is damaged: %v", err)
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeDir {
			continue
		}
		name := path.Clean(strings.ReplaceAll(header.Name, "\\", "/"))
		if name == "." {
			continue
		}
		if path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") || strings.ContainsRune(name, 0) {
			return nil, failf("The uploaded project contains an unsafe path: %q.", header.Name)
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		if !strings.HasPrefix(target, rootWith) {
			return nil, failf("The uploaded project contains an unsafe path: %q.", header.Name)
		}
		if header.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return nil, err
			}
			continue
		}
		if len(files) >= maxSourceFiles {
			return nil, failf("The uploaded project has more than %d files.", maxSourceFiles)
		}
		total += header.Size
		if header.Size < 0 || total > maxSourceUnpackedSize {
			return nil, failf("The uploaded project is larger than %d MB unpacked.", maxSourceUnpackedSize>>20)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		mode := os.FileMode(0o644)
		if header.Mode&0o111 != 0 {
			mode = 0o755
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			return nil, err
		}
		_, copyErr := io.Copy(out, archive)
		closeErr := out.Close()
		if copyErr != nil {
			return nil, failf("The uploaded project archive is damaged: %v", copyErr)
		}
		if closeErr != nil {
			return nil, closeErr
		}
		files = append(files, name)
	}
	if len(files) == 0 {
		return nil, failf("The uploaded project archive is empty.")
	}
	sort.Strings(files)
	return files, nil
}

// runInstall installs the project's dependencies with the package manager its
// lockfile names, reproducibly where the manager can.
func runInstall(ctx context.Context, dir string, env []string, out io.Writer) error {
	type manager struct {
		lockfile string
		command  string
		args     []string
	}
	managers := []manager{
		{"bun.lock", "bun", []string{"install", "--frozen-lockfile"}},
		{"bun.lockb", "bun", []string{"install", "--frozen-lockfile"}},
		{"pnpm-lock.yaml", "pnpm", []string{"install", "--frozen-lockfile"}},
		{"yarn.lock", "yarn", []string{"install", "--frozen-lockfile"}},
		{"package-lock.json", "npm", []string{"ci", "--no-audit", "--no-fund"}},
	}
	for _, m := range managers {
		if _, err := os.Stat(filepath.Join(dir, m.lockfile)); err != nil {
			continue
		}
		if _, err := exec.LookPath(m.command); err != nil {
			return failf("The project uses %s (%s) but %s is not installed on the build server.", m.command, m.lockfile, m.command)
		}
		if err := runCommand(ctx, dir, env, out, m.command, m.args...); err != nil {
			return failf("%s install failed: %v", m.command, err)
		}
		return nil
	}
	if err := runCommand(ctx, dir, env, out, "npm", "install", "--no-audit", "--no-fund"); err != nil {
		return failf("npm install failed: %v", err)
	}
	return nil
}

// resolvedExpoConfig is what the build records of the project's own config.
type resolvedExpoConfig struct {
	Version        string
	VersionCode    string
	RuntimeVersion string
	SdkVersion     string
}

// resolveExpoConfig reads the public Expo config with the channel and profile
// environment applied, which is exactly what gets baked into the APK. A
// failure only leaves the fields empty.
func resolveExpoConfig(ctx context.Context, dir string, env []string, expoBin string) resolvedExpoConfig {
	cmd := exec.CommandContext(ctx, expoBin, "config", "--json", "--type", "public")
	cmd.Dir = dir
	cmd.Env = env
	output, err := cmd.Output()
	if err != nil {
		return resolvedExpoConfig{}
	}
	var parsed struct {
		Version        string `json:"version"`
		SdkVersion     string `json:"sdkVersion"`
		RuntimeVersion any    `json:"runtimeVersion"`
		Android        struct {
			VersionCode any `json:"versionCode"`
		} `json:"android"`
	}
	if err := json.Unmarshal(output, &parsed); err != nil {
		return resolvedExpoConfig{}
	}
	resolved := resolvedExpoConfig{Version: parsed.Version, SdkVersion: parsed.SdkVersion}
	if runtimeVersion, ok := parsed.RuntimeVersion.(string); ok {
		resolved.RuntimeVersion = runtimeVersion
	}
	switch code := parsed.Android.VersionCode.(type) {
	case float64:
		resolved.VersionCode = fmt.Sprintf("%d", int64(code))
	case string:
		resolved.VersionCode = code
	}
	return resolved
}

// findBuiltAPK picks the APK Gradle produced. With ABI splits there is one
// per ABI; the universal one installs everywhere, so it wins.
func findBuiltAPK(androidDir string) (string, error) {
	root := filepath.Join(androidDir, "app", "build", "outputs", "apk")
	var apks []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(strings.ToLower(d.Name()), ".apk") {
			apks = append(apks, p)
		}
		return nil
	})
	if len(apks) == 0 {
		return "", errors.New("no APK")
	}
	score := func(p string) int {
		name := strings.ToLower(filepath.Base(p))
		switch {
		case strings.Contains(name, "universal"):
			return 0
		case strings.Contains(name, "unaligned"):
			return 3
		case strings.HasPrefix(name, "app-") && strings.Count(name, "-") == 2:
			// app-<variant>-<abi>.apk is one ABI split of several.
			return 2
		default:
			return 1
		}
	}
	sort.SliceStable(apks, func(i, j int) bool { return score(apks[i]) < score(apks[j]) })
	return apks[0], nil
}

// runCommand runs one step of the build with its output going to the log. The
// command is never run through a shell.
func runCommand(ctx context.Context, dir string, env []string, out io.Writer, name string, args ...string) error {
	fmt.Fprintf(out, "$ %s %s\n", filepath.Base(name), strings.Join(args, " "))
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout = out
	cmd.Stderr = out
	prepareProcessGroup(cmd)
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return fmt.Errorf("exited with code %d", exitErr.ExitCode())
		}
		return err
	}
	return nil
}

// buildLogSink collects the output of a build and writes it to the job's log
// every logFlushInterval. The same round trip is the job's heartbeat, and it
// is where a cancel request is noticed.
type buildLogSink struct {
	repo   BuildJobRepository
	jobId  int64
	mu     sync.Mutex
	buf    strings.Builder
	done   chan struct{}
	exited chan struct{}
}

func newBuildLogSink(repo BuildJobRepository, jobId int64) *buildLogSink {
	return &buildLogSink{repo: repo, jobId: jobId, done: make(chan struct{}), exited: make(chan struct{})}
}

func (b *buildLogSink) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	// A TEXT column refuses NUL bytes and invalid UTF-8.
	b.buf.WriteString(strings.ToValidUTF8(strings.ReplaceAll(string(p), "\x00", ""), "�"))
	return len(p), nil
}

func (b *buildLogSink) take() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	chunk := b.buf.String()
	b.buf.Reset()
	return chunk
}

// start begins flushing and returns a function telling whether the job was
// canceled by request; cancelRun stops the running build when it was.
func (b *buildLogSink) start(ctx context.Context, cancelRun context.CancelFunc) func() bool {
	var (
		mu       sync.Mutex
		canceled bool
	)
	go func() {
		defer close(b.exited)
		ticker := time.NewTicker(logFlushInterval)
		defer ticker.Stop()
		flush := func() {
			flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			requested, err := b.repo.AppendBuildJobLog(flushCtx, b.jobId, b.take(), maxBuildLogSize)
			if err == nil && requested {
				mu.Lock()
				canceled = true
				mu.Unlock()
				cancelRun()
			}
		}
		for {
			select {
			case <-b.done:
				flush()
				return
			case <-ticker.C:
				flush()
			}
		}
	}()
	return func() bool {
		mu.Lock()
		defer mu.Unlock()
		return canceled
	}
}

// stop flushes what is left and ends the flushing.
func (b *buildLogSink) stop() {
	close(b.done)
	<-b.exited
}
