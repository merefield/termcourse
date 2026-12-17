//go:build unix

package update

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdateUsesEmbeddedUnixInstaller(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "my termcourse ' $name")
	if err := os.WriteFile(target, []byte("original"), 0755); err != nil {
		t.Fatal(err)
	}
	// Stop at the first download. The standalone installer tests cover
	// extraction, verification, staging, rollback and other platforms.
	curl := `#!/bin/sh
set -eu
for arg do url=$arg; done
printf '%s\n' "$url" "$TERMCOURSE_BIN_NAME" >&2
exit 7
`
	if err := os.WriteFile(filepath.Join(dir, "curl"), []byte(curl), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("TERMCOURSE_BIN_DIR", "/not-the-target")
	t.Setenv("TERMCOURSE_BIN_NAME", "other")
	t.Setenv("TERMCOURSE_GITHUB_URL", "http://mirror.invalid")
	t.Setenv("TERMCOURSE_REPOSITORY", "other/project")
	var out, errOut bytes.Buffer
	err := updateCopy(t.Context(), "v1.0.0", "v1.1.0", target, targetInfo(t, target), releaseInstall, false, &out, &errOut)
	if err == nil || !strings.Contains(errOut.String(), "https://github.com/merefield/termcourse/releases/download/v1.1.0/termcourse_1.1.0_") ||
		!strings.Contains(errOut.String(), filepath.Base(target)) || strings.Contains(out.String(), "Updated to") {
		t.Fatalf("wrong installer invocation: %v // %s // %s", err, out.String(), errOut.String())
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "original" {
		t.Fatalf("failed update changed the binary: %s %v", got, err)
	}
}

func TestUpdateGoInstallStagesAndVerifies(t *testing.T) {
	for _, tc := range []struct{ version, want string }{
		{"1.1.0", "termcourse 1.1.0"},
		{"1.0.9", "original"},
	} {
		dir := t.TempDir()
		target := filepath.Join(dir, "my termcourse")
		if err := os.WriteFile(target, []byte("original"), 0755); err != nil {
			t.Fatal(err)
		}
		goTool := `#!/bin/sh
set -eu
[ "$*" = 'install github.com/merefield/termcourse/cmd/termcourse@v1.1.0' ]
[ "$GOWORK" = off ]
[ "$GOBIN" -ef . ]
printf '#!/bin/sh\necho "termcourse %s"\n' "$TEST_BUILD_VERSION" > "$GOBIN/termcourse"
chmod +x "$GOBIN/termcourse"
`
		if err := os.WriteFile(filepath.Join(dir, "go"), []byte(goTool), 0755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
		t.Setenv("TEST_BUILD_VERSION", tc.version)
		t.Setenv("GOBIN", dir)
		err := updateCopy(t.Context(), "v1.0.0", "v1.1.0", target, targetInfo(t, target), goInstall, false, io.Discard, io.Discard)
		if (err != nil) != (tc.want == "original") {
			t.Fatalf("updating to %s: %v", tc.version, err)
		}
		if got, err := os.ReadFile(target); err != nil || !strings.Contains(string(got), tc.want) {
			t.Fatalf("installed %q, %v", got, err)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
			t.Fatalf("unexpected files: %v, %v", entries, err)
		}
	}
}
