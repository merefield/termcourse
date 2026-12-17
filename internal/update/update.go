// Package update checks for stable GitHub releases and updates this executable.
// Adapted from Codexometer v0.38.0 (MIT).
package update

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
	"unicode"

	"golang.org/x/mod/semver"
)

const (
	updateModule  = "github.com/merefield/termcourse"
	updatePackage = updateModule + "/cmd/termcourse"
	latestURL     = "https://api.github.com/repos/merefield/termcourse/releases/latest"
)

// Set only by GoReleaser. A tagged checkout can have the exact same display
// version as a release; never replace it based on the version string alone.
var releaseBuild string

// Run handles the explicit update subcommand without starting the application.
func Run(ctx context.Context, args []string, version string, stdout, stderr io.Writer) error {
	return run(ctx, args, version, stdout, stderr, &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	})
}

func run(ctx context.Context, args []string, version string, stdout, stderr io.Writer, client *http.Client) error {
	const usage = "Usage: termcourse update [--check]"
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(stdout, usage)
		fmt.Fprintln(stdout, "Update this executable to the latest stable release. --check only reports versions.")
		return nil
	}
	if len(args) > 1 || (len(args) == 1 && args[0] != "--check") {
		return errors.New(usage)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	path, err := os.Executable()
	if err != nil {
		return err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	target, err := os.Lstat(path)
	if err != nil {
		return err
	}
	tag, err := latestRelease(ctx, client)
	if err != nil {
		return err
	}
	current := "v" + version
	build, _ := debug.ReadBuildInfo()
	return updateCopy(ctx, current, tag, path, target, installation(current, path, build), len(args) == 1, stdout, stderr)
}

func latestRelease(ctx context.Context, client *http.Client) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "termcourse-update")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("check GitHub releases: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub release check returned HTTP %d; try again later", resp.StatusCode)
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      bool
		Prerelease bool
	}
	data, err := io.ReadAll(http.MaxBytesReader(nil, resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read GitHub release: %w", err)
	}
	if json.Unmarshal(data, &release) != nil || release.Draft || release.Prerelease ||
		release.Tag == "" || semver.Canonical(release.Tag) != release.Tag || semver.Prerelease(release.Tag) != "" {
		return "", fmt.Errorf("GitHub did not return a valid stable release tag")
	}
	return release.Tag, nil
}

type installKind int

const (
	localBuild installKind = iota
	releaseInstall
	goInstall
)

func installation(tag, path string, build *debug.BuildInfo) installKind {
	if releaseBuild == "true" {
		return releaseInstall
	}
	if build != nil && build.Path == updatePackage && build.Main.Path == updateModule && build.Main.Sum != "" &&
		build.Main.Replace == nil && build.Main.Version == tag && semver.Prerelease(tag) == "" &&
		!transientGoExecutable(path) {
		return goInstall
	}
	return localBuild
}

// A tagged go run has the same module metadata as go install, but its
// executable lives in Go's temporary or content-addressed build cache. Those
// files are ephemeral and must never be treated as the user's installation.
func transientGoExecutable(path string) bool {
	if cache := os.Getenv("GOCACHE"); cache != "" && cache != "off" && pathWithin(path, cache) {
		return true
	}
	if cache, err := os.UserCacheDir(); err == nil && pathWithin(path, filepath.Join(cache, "go-build")) {
		return true
	}
	// Settings from 'go env -w' need not be exported to the child, and
	// os.Executable may resolve a symlink in the cache or temporary root.
	dir := filepath.Dir(path)
	if hash, ok := strings.CutSuffix(filepath.Base(dir), "-d"); ok && len(hash) == 64 {
		_, err := hex.DecodeString(hash)
		return err == nil
	}
	return filepath.Base(dir) == "exe" && strings.HasPrefix(filepath.Base(filepath.Dir(filepath.Dir(dir))), "go-build")
}

func pathWithin(path, directory string) bool {
	relative, err := filepath.Rel(directory, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func updateCopy(ctx context.Context, current, latest, path string, target os.FileInfo, kind installKind, check bool, stdout, stderr io.Writer) error {
	if strings.IndexFunc(path, unicode.IsControl) >= 0 {
		return fmt.Errorf("unsafe installation target %q", path)
	}
	fmt.Fprintf(stdout, "Termcourse %s  //  Latest stable %s\n", current, latest)
	if kind == localBuild || !semver.IsValid(current) {
		fmt.Fprintln(stdout, "Local or unrecognised build. Update your checkout and rebuild, or use the release installer.")
		if check {
			return nil
		}
		return fmt.Errorf("not replacing %q", path)
	}
	switch semver.Compare(current, latest) {
	case 0:
		fmt.Fprintln(stdout, "Already up to date.")
		return nil
	case 1:
		fmt.Fprintln(stdout, "This copy is newer than the latest stable release. Not downgrading.")
		return nil
	}
	fmt.Fprintf(stdout, "Release notes: https://%s/releases/tag/%s\n", updateModule, latest)
	if managedInstall(path) {
		fmt.Fprintf(stdout, "Use your package manager to update %s.\n", path)
		if check {
			return nil
		}
		return fmt.Errorf("not replacing a package-managed installation")
	}
	if check {
		fmt.Fprintf(stdout, "Update available for %s. Run termcourse update to install it.\n", path)
		return nil
	}
	if err := verifyTarget(path, target); err != nil {
		return err
	}
	if !target.Mode().IsRegular() {
		return fmt.Errorf("unsafe installation target %q", path)
	}
	fmt.Fprintf(stdout, "Updating %s to %s…\n", path, latest)
	if err := installUpdate(ctx, path, target, latest, kind, stdout, stderr); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Updated to %s. Restart any open Termcourse sessions to use it.\n", latest)
	return nil
}

// Check the resolved path, not the symlink placed on PATH by package managers.
func managedInstall(path string) bool {
	path = strings.ToLower(filepath.ToSlash(path))
	for _, part := range []string{"/cellar/", "/caskroom/", "/nix/store/", "/snap/", "/scoop/apps/", "/chocolatey/", "/winget/packages/"} {
		if strings.Contains(path, part) {
			return true
		}
	}
	return strings.HasPrefix(path, "/usr/bin/") || strings.HasPrefix(path, "/bin/")
}
