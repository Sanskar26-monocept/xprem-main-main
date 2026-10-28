package services

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"xprem/internal/types"
)

type tarEntry struct {
	name     string
	body     string
	typeflag byte
	mode     int64
	link     string
}

func makeArchive(t *testing.T, entries ...tarEntry) *bytes.Reader {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		flag := e.typeflag
		if flag == 0 {
			flag = tar.TypeReg
		}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		header := &tar.Header{Name: e.name, Typeflag: flag, Mode: mode, Linkname: e.link}
		if flag == tar.TypeReg {
			header.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if flag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	tw.Close()
	gz.Close()
	return bytes.NewReader(buf.Bytes())
}

func TestExtractProjectArchiveWritesFiles(t *testing.T) {
	dir := t.TempDir()
	files, err := extractProjectArchive(makeArchive(t,
		tarEntry{name: "package.json", body: "{}"},
		tarEntry{name: "src/app/index.tsx", body: "x"},
		tarEntry{name: "android/gradlew", body: "#!/bin/sh", mode: 0o755},
	), dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(files, ",") != "android/gradlew,package.json,src/app/index.tsx" {
		t.Fatalf("files = %v", files)
	}
	if body, _ := os.ReadFile(filepath.Join(dir, "src", "app", "index.tsx")); string(body) != "x" {
		t.Fatalf("content = %q", body)
	}
}

func TestExtractProjectArchiveRefusesUnsafePaths(t *testing.T) {
	for _, name := range []string{"../evil", "a/../../evil", "/etc/passwd", "..\\evil"} {
		dir := t.TempDir()
		_, err := extractProjectArchive(makeArchive(t, tarEntry{name: name, body: "x"}), dir)
		if err == nil {
			t.Errorf("%q was accepted", name)
		}
		if _, statErr := os.Stat(filepath.Join(filepath.Dir(dir), "evil")); statErr == nil {
			t.Errorf("%q escaped the directory", name)
		}
	}
}

func TestExtractProjectArchiveSkipsLinks(t *testing.T) {
	dir := t.TempDir()
	files, err := extractProjectArchive(makeArchive(t,
		tarEntry{name: "link", typeflag: tar.TypeSymlink, link: "/etc/passwd"},
		tarEntry{name: "package.json", body: "{}"},
	), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != "package.json" {
		t.Fatalf("files = %v", files)
	}
	if _, err := os.Lstat(filepath.Join(dir, "link")); err == nil {
		t.Fatal("a symlink was created")
	}
}

func TestExtractProjectArchiveRejectsNonArchives(t *testing.T) {
	if _, err := extractProjectArchive(strings.NewReader("not gzip"), t.TempDir()); err == nil {
		t.Fatal("plain text was accepted")
	}
	if _, err := extractProjectArchive(makeArchive(t), t.TempDir()); err == nil {
		t.Fatal("an empty archive was accepted")
	}
}

func encodeConfig(t *testing.T, cfg map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func TestParseBuildJobConfigDefaults(t *testing.T) {
	cfg, err := ParseBuildJobConfig(encodeConfig(t, map[string]any{"message": "fix\nbody"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Profile != "production" || cfg.GradleCommand != "assembleRelease" || cfg.Message != "fix" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestParseBuildJobConfigAcceptsAProfile(t *testing.T) {
	cfg, err := ParseBuildJobConfig(encodeConfig(t, map[string]any{
		"profile":       "preview",
		"gradleCommand": "assemblePreviewRelease",
		"env":           map[string]string{"API_URL": "https://staging.example.com"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Profile != "preview" || cfg.Env["API_URL"] == "" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestParseBuildJobConfigRefusesBadInput(t *testing.T) {
	cases := map[string]map[string]any{
		"shell in gradle command": {"gradleCommand": "assembleRelease; rm -rf /"},
		"not an assemble task":    {"gradleCommand": "clean"},
		"reserved variable":       {"env": map[string]string{"PATH": "/tmp"}},
		"reserved, other case":    {"env": map[string]string{"node_options": "--require x"}},
		"invalid variable name":   {"env": map[string]string{"A-B": "1"}},
		"path in profile name":    {"profile": "../x"},
	}
	for name, cfg := range cases {
		if _, err := ParseBuildJobConfig(encodeConfig(t, cfg)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := ParseBuildJobConfig(""); err == nil {
		t.Error("an empty header was accepted")
	}
	if _, err := ParseBuildJobConfig(strings.Repeat("a", maxBuildConfigHeader+1)); err == nil {
		t.Error("an oversized header was accepted")
	}
}

func TestBuildEnvironmentKeepsServerSecretsOut(t *testing.T) {
	t.Setenv("DB_URL", "postgres://secret")
	t.Setenv("PATH", "/usr/bin")
	env := buildEnvironment(&types.BuildJob{Channel: "preview", Env: map[string]string{"API_URL": "x"}}, "/home/job")
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "DB_URL") || strings.Contains(joined, "secret") {
		t.Fatalf("server env leaked: %s", joined)
	}
	for _, want := range []string{"RELEASE_CHANNEL=preview", "API_URL=x", "HOME=/home/job", "PATH=/usr/bin"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %s in %s", want, joined)
		}
	}
}

func TestFindBuiltAPKPrefersUniversal(t *testing.T) {
	androidDir := t.TempDir()
	apkDir := filepath.Join(androidDir, "app", "build", "outputs", "apk", "release")
	if err := os.MkdirAll(apkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"app-arm64-v8a-release.apk", "app-universal-release.apk", "app-x86-release.apk"} {
		if err := os.WriteFile(filepath.Join(apkDir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := findBuiltAPK(androidDir)
	if err != nil || filepath.Base(got) != "app-universal-release.apk" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := findBuiltAPK(t.TempDir()); err == nil {
		t.Fatal("found an APK where there is none")
	}
}
