package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/merefield/termcourse"
	"github.com/merefield/termcourse/internal/i18n"
	"github.com/merefield/termcourse/internal/theme"
)

func TestParseArgs(t *testing.T) {
	options, err := parseArgs([]string{"--lang=fr", "--theme", "slate", "--theme-file", "colors.yml", "--api-key", "key", "meta.discourse.org"})
	if err != nil {
		t.Fatal(err)
	}
	if options.lang != "fr" || options.theme != "slate" || options.themeFile != "colors.yml" || options.apiKey != "key" || options.baseURL != "meta.discourse.org" {
		t.Fatalf("options = %#v", options)
	}
}

func TestParseArgsRejectsMissingOptionValues(t *testing.T) {
	for _, argv := range [][]string{
		{"--theme", "--lang", "fr", "meta.discourse.org"},
		{"--theme="},
	} {
		if _, err := parseArgs(argv); err == nil || !strings.Contains(err.Error(), "--theme requires a value") {
			t.Fatalf("parseArgs(%q) error = %v", argv, err)
		}
	}
}

func TestUpdateRunsBeforeForumSetup(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TERMCOURSE_THEME", "missing")
	if err := os.WriteFile(".env", []byte("TERMCOURSE_UPDATE_TEST=loaded\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		flag string
		want int
	}{{"--help", 0}, {"--force", 1}} {
		var out bytes.Buffer
		if status := Run([]string{"update", tc.flag}, nil, &out, &out); status != tc.want || !strings.Contains(out.String(), "Usage: termcourse update") {
			t.Fatalf("update %s: %d: %s", tc.flag, status, out.String())
		}
	}
	var probe bytes.Buffer
	if status := Run([]string{"--version"}, nil, &probe, &probe); status != 0 {
		t.Fatalf("version probe: %d: %s", status, probe.String())
	}
	if os.Getenv("TERMCOURSE_UPDATE_TEST") == "loaded" {
		t.Fatal("update or version probe loaded forum .env")
	}
}

func TestVersionFlagNeedsNoURLOrAuthentication(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if status := Run([]string{"--version"}, os.Stdin, &stdout, &stderr); status != 0 {
		t.Fatalf("status = %d, stderr = %q", status, stderr.String())
	}
	expected := "termcourse " + termcourse.CurrentVersion() + "\n"
	if stdout.String() != expected {
		t.Fatalf("version output = %q, want %q", stdout.String(), expected)
	}
}

func TestParseThemesCommandWithOptionalName(t *testing.T) {
	options, err := parseArgs([]string{"themes", "hacker"})
	if err != nil || options.command != "themes" || options.theme != "hacker" {
		t.Fatalf("options = %#v, %v", options, err)
	}
	if _, err := parseArgs([]string{"themes", "hacker", "extra"}); err == nil {
		t.Fatal("extra theme argument should fail")
	}
}

func TestThemeSelectionUsesCLIThenEnvironmentThenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theme.yml")
	body := "theme: rust\nthemes:\n  ocean:\n    primary: '#010203'\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog, err := theme.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TERMCOURSE_THEME", "slate")
	selected, err := resolveTheme(catalog, cliOptions{theme: "hacker"})
	if err != nil || selected.Name != "hacker" {
		t.Fatalf("CLI theme = %#v, %v", selected, err)
	}
	selected, err = resolveTheme(catalog, cliOptions{})
	if err != nil || selected.Name != "slate" {
		t.Fatalf("environment theme = %#v, %v", selected, err)
	}
	t.Setenv("TERMCOURSE_THEME", "")
	selected, err = resolveTheme(catalog, cliOptions{})
	if err != nil || selected.Name != "rust" {
		t.Fatalf("file theme = %#v, %v", selected, err)
	}
}

func TestThemesCommandListsAllOrPreviewsOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theme.yml")
	if err := os.WriteFile(path, []byte("themes:\n  ocean:\n    primary: '#010203'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TERMCOURSE_THEME", "slate")
	t.Setenv("TERMCOURSE_COLOR_MODE", "truecolor")
	for _, test := range []struct {
		argv   []string
		prefix string
	}{
		{[]string{"themes", "--theme-file", path}, "default ("},
		{[]string{"themes", "ocean", "--theme-file", path}, "ocean ("},
	} {
		var stdout, stderr bytes.Buffer
		if status := Run(test.argv, os.Stdin, &stdout, &stderr); status != 0 {
			t.Fatalf("status = %d, stderr = %q", status, stderr.String())
		}
		if !strings.HasPrefix(stdout.String(), test.prefix) {
			t.Fatalf("preview = %q, want prefix %q", stdout.String(), test.prefix)
		}
	}
}

func TestMFARequiredDoesNotTreatFalseAsRequired(t *testing.T) {
	if mfaRequired(map[string]any{"second_factor_required": false}) {
		t.Fatal("false second_factor_required should not prompt")
	}
	if !mfaRequired(map[string]any{"requires_second_factor": true}) {
		t.Fatal("true requires_second_factor should prompt")
	}
}

func TestHelpSupportsEveryLocaleWithoutAuthentication(t *testing.T) {
	for _, locale := range i18n.AvailableLocales {
		t.Run(locale, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if status := Run([]string{"--lang", locale, "--help"}, os.Stdin, &stdout, &stderr); status != 0 {
				t.Fatalf("help failed: %s", stderr.String())
			}
			help := stdout.String()
			if !strings.Contains(help, i18n.Tr(locale, "cli.usage")) || !strings.Contains(help, "termcourse update [--check]") || strings.Contains(help, "%{") {
				t.Fatal("untranslated help or placeholder", help)
			}
			for _, code := range i18n.AvailableLocales {
				if !strings.Contains(help, code) {
					t.Errorf("locale %q not advertised", code)
				}
			}
		})
	}
}

func TestAnonymousFlagIsExplicitAndTakesNoValue(t *testing.T) {
	for _, argv := range [][]string{
		{"--anonymous", "meta.discourse.org"},
		{"meta.discourse.org", "--anonymous"},
		{"--anon", "meta.discourse.org"},
		{"meta.discourse.org", "-a"},
		{"--api-key", "configured", "--anonymous", "meta.discourse.org"},
	} {
		options, err := parseArgs(argv)
		if err != nil || !options.anonymous || options.baseURL != "meta.discourse.org" {
			t.Fatalf("parseArgs(%q) = %#v, %v", argv, options, err)
		}
	}
	options, err := parseArgs([]string{"meta.discourse.org"})
	if err != nil || options.anonymous {
		t.Fatalf("ordinary login changed: %#v, %v", options, err)
	}
	for _, flag := range []string{"-a", "--anon", "--anonymous"} {
		if _, err := parseArgs([]string{flag + "=false", "meta.discourse.org"}); err == nil {
			t.Errorf("%s accepted a value", flag)
		}
	}
	var stdout, stderr bytes.Buffer
	if status := Run([]string{"--help"}, os.Stdin, &stdout, &stderr); status != 0 || !strings.Contains(stdout.String(), "-a, --anon, --anonymous") {
		t.Fatal("anonymous flags missing from help")
	}
}
