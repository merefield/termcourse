package update

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

func TestUpdateArguments(t *testing.T) {
	for _, tc := range []struct {
		args        string
		fetch, fail bool
		want        string
	}{
		{"", true, false, "Already up to date"},
		{"--check", true, false, "Update available"},
		{"-h", false, false, "Usage: termcourse update"},
		{"--help", false, false, "Usage: termcourse update"},
		{"--check extra", false, true, "Usage: termcourse update"},
		{"--force", false, true, "Usage: termcourse update"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			asRelease(t)
			var out bytes.Buffer
			calls := 0
			client := &http.Client{Transport: updateTransport(func(req *http.Request) (*http.Response, error) {
				if _, ok := req.Context().Deadline(); !ok {
					t.Fatal("unbounded update")
				}
				calls++
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"tag_name":"v1.2.3"}`))}, nil
			})}
			version := "1.2.3"
			if tc.args == "--check" {
				version = "1.2.2"
			}
			err := run(t.Context(), strings.Fields(tc.args), version, &out, &out, client)
			if err != nil {
				out.WriteString(err.Error())
			}
			if (err != nil) != tc.fail || (calls == 1) != tc.fetch || calls > 1 || !strings.Contains(out.String(), tc.want) {
				t.Fatalf("calls=%d, err=%v, output=%q", calls, err, out.String())
			}
		})
	}
}

func asRelease(t *testing.T) {
	t.Helper()
	original := releaseBuild
	t.Cleanup(func() { releaseBuild = original })
	releaseBuild = "true"
}

func targetInfo(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

type updateTransport func(*http.Request) (*http.Response, error)

func (f updateTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLatestRelease(t *testing.T) {
	for _, tc := range []struct {
		name       string
		body       string
		httpStatus int
		want       string
	}{
		{"stable", `{"tag_name":"v0.10.1","draft":false,"prerelease":false}`, 200, "v0.10.1"},
		{"prerelease", `{"tag_name":"v1.0.0","prerelease":true}`, 200, ""},
		{"draft", `{"tag_name":"v1.0.0","draft":true}`, 200, ""},
		{"rc", `{"tag_name":"v1.0.0-rc.1"}`, 200, ""},
		{"short", `{"tag_name":"v1.2"}`, 200, ""},
		{"missing", `{}`, 200, ""},
		{"injection", `{"tag_name":"v1.2.3; echo bad"}`, 200, ""},
		{"garbage", `{"tag_name":"v1.2.3"} <bad>`, 200, ""},
		{"too large", `{"tag_name":"v1.2.3"}` + strings.Repeat(" ", 1<<20), 200, ""},
		{"rate limited", `{"tag_name":"v1.2.3"}`, 403, ""},
		{"network error", "", 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: updateTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != "https://api.github.com/repos/merefield/termcourse/releases/latest" ||
					r.Method != "GET" || r.Header.Get("Authorization") != "" {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
				}
				if tc.httpStatus == 0 {
					return nil, errors.New("offline")
				}
				return &http.Response{StatusCode: tc.httpStatus, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			got, err := latestRelease(t.Context(), client)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}

func TestUpdateInstallationIdentity(t *testing.T) {
	const tag = "v1.2.3"
	for _, tc := range []struct {
		mod  debug.Module
		path string
		want installKind
	}{
		{debug.Module{Path: updateModule, Version: tag, Sum: "h1:abc"}, filepath.Join(t.TempDir(), "bin", "termcourse"), goInstall},
		{debug.Module{Path: updateModule, Version: tag}, filepath.Join(t.TempDir(), "termcourse"), localBuild},
		{debug.Module{Path: updateModule, Version: tag, Sum: "h1:abc", Replace: &debug.Module{}}, filepath.Join(t.TempDir(), "termcourse"), localBuild},
		{debug.Module{Path: "example.com/fork", Version: tag, Sum: "h1:abc"}, filepath.Join(t.TempDir(), "termcourse"), localBuild},
		{debug.Module{Path: updateModule, Version: "(devel)"}, filepath.Join(t.TempDir(), "termcourse"), localBuild},
	} {
		if got := installation(tag, tc.path, &debug.BuildInfo{Path: updatePackage, Main: tc.mod}); got != tc.want {
			t.Fatalf("origin of %#v: got %v, want %v", tc.mod, got, tc.want)
		}
	}
	asRelease(t)
	if installation(tag, "termcourse", nil) != releaseInstall {
		t.Fatal("GoReleaser binary not recognised")
	}
}

func TestUpdateRejectsTransientGoExecutables(t *testing.T) {
	const tag = "v1.2.3"
	build := &debug.BuildInfo{Path: updatePackage, Main: debug.Module{Path: updateModule, Version: tag, Sum: "h1:abc"}}
	cache := t.TempDir()
	t.Setenv("GOCACHE", cache)
	for _, path := range []string{
		filepath.Join(cache, "ab", "cached-termcourse"),
		filepath.Join(os.TempDir(), "go-build123", "b001", "exe", "termcourse"),
		filepath.Join(t.TempDir(), "custom", "go-build123", "b001", "exe", "termcourse"),
		filepath.Join(t.TempDir(), "custom", "77", strings.Repeat("7", 64)+"-d", "termcourse"),
	} {
		if got := installation(tag, path, build); got != localBuild {
			t.Errorf("transient executable %q classified as %v", path, got)
		}
	}
}

func TestUpdateSkipsInstallation(t *testing.T) {
	for _, tc := range []struct {
		current, latest string
		kind            installKind
		path            string
		check, fail     bool
		message         string
	}{
		{"v0.9.9", "v0.10.0", releaseInstall, "missing", true, false, "Update available"},
		{"v0.9.9", "v0.10.0", goInstall, "missing", true, false, "Update available"},
		{"v0.10.0", "v0.9.9", releaseInstall, "missing", false, false, "Not downgrading"},
		{"v0.10.0", "v0.10.0", goInstall, "missing", false, false, "Already up to date"},
		{"v1.2.3", "v1.2.4", releaseInstall, "unsafe\nname", false, true, ""},
		{"v1.2.3", "v1.2.4", localBuild, "missing", false, true, "rebuild"},
		{"v1.2.3+dirty", "v1.2.4", localBuild, "missing", true, false, "rebuild"},
		{"v1.2.3", "v1.2.4", releaseInstall, "/opt/homebrew/Cellar/termcourse/1.2.3/bin/termcourse", false, true, "package manager"},
		{"v1.2.3", "v1.2.4", releaseInstall, "C:/Users/name/scoop/apps/termcourse/current/termcourse.exe", true, false, "package manager"},
	} {
		var out bytes.Buffer
		err := updateCopy(t.Context(), tc.current, tc.latest, tc.path, nil, tc.kind, tc.check, &out, &out)
		if (err != nil) != tc.fail || !strings.Contains(out.String(), tc.message) || strings.Contains(out.String(), "Updated to") {
			t.Errorf("%+v: %v: %s", tc, err, out.String())
		}
	}
}

func TestUpdateEnvironment(t *testing.T) {
	for _, name := range []string{"TERMCOURSE_REPOSITORY", "TERMCOURSE_GITHUB_URL", "TERMCOURSE_GITHUB_API_URL", "TERMCOURSE_VERSION", "TERMCOURSE_BIN_NAME", "TERMCOURSE_BIN_DIR", "OPENAI_API_KEY", "TERMCOURSE_UPDATE_SHA256", "CUSTOM_API_KEY", "BASH_ENV", "TAR_OPTIONS", "DISCOURSE_PASSWORD", "DISCOURSE_API_KEY", "GH_TOKEN", "GITHUB_TOKEN"} {
		t.Setenv(name, "must-not-inherit")
	}
	t.Setenv("HTTPS_PROXY", "https://proxy.invalid")
	env := strings.Join(updateEnvironment(), "\n")
	if strings.Contains(env, "must-not-inherit") || !strings.Contains(env, "HTTPS_PROXY=https://proxy.invalid") {
		t.Fatal("installer environment leaked credentials/overrides or lost proxy settings")
	}
	if os.Getenv("TERMCOURSE_BIN_DIR") != "must-not-inherit" {
		t.Fatal("update mutated the caller's environment")
	}
}

func TestUpdateSkipsNonFile(t *testing.T) {
	dir := t.TempDir()
	err := updateCopy(t.Context(), "v1.0.0", "v2.0.0", dir, targetInfo(t, dir), releaseInstall, false, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "unsafe installation target") {
		t.Fatalf("accepted a directory: %v", err)
	}
}

func TestUpdateRejectsTargetChangedDuringCheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app")
	if err := os.WriteFile(path, []byte("one"), 0755); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil || verifyTarget(path, info) != nil {
		t.Fatal("unchanged file rejected", err)
	}
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("two"), 0755); err != nil {
		t.Fatal(err)
	}
	if verifyTarget(path, info) == nil {
		t.Fatal("replacement not detected")
	}
}

func TestUpdateReplacesRunningExecutable(t *testing.T) {
	// Only the disposable copy of this test binary may replace itself.
	if dir := os.Getenv("TERMCOURSE_TEST_SWAP_DIR"); dir != "" {
		path, err := os.Executable()
		if err != nil || path != filepath.Join(dir, "update-fixture.exe") {
			t.Fatalf("not the isolated test binary: %v", err)
		}
		candidate := filepath.Join(dir, "stage", "new.exe")
		if err := replaceExecutable(path, candidate, os.Stderr); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "update-fixture.exe")
	if err := os.WriteFile(target, data, 0755); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(dir, "stage")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "new.exe"), []byte("updated"), 0755); err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(t.Context(), target, "-test.run=^TestUpdateReplacesRunningExecutable$")
	child.Env = append(os.Environ(), "TERMCOURSE_TEST_SWAP_DIR="+dir)
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("replace running binary: %v: %s", err, out)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "updated" {
		t.Fatalf("wrong replacement (%d bytes): %v", len(got), err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		remaining, err := os.ReadDir(stage)
		if errors.Is(err, os.ErrNotExist) || (err == nil && len(remaining) == 0) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("unexpected leftovers: %v, %v", remaining, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestUpdateRestoresOldCopyIfReplacementFails(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "old.exe")
	if err := os.WriteFile(target, []byte("original"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := replaceExecutable(target, filepath.Join(dir, "missing.exe"), io.Discard); err == nil {
		t.Fatal("non-existent replacement reported success")
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "original" {
		t.Fatalf("old executable lost: %q, %v", got, err)
	}
}
