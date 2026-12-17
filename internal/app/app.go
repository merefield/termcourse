package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"

	"github.com/merefield/termcourse"
	"github.com/merefield/termcourse/internal/config"
	"github.com/merefield/termcourse/internal/discourse"
	"github.com/merefield/termcourse/internal/i18n"
	"github.com/merefield/termcourse/internal/theme"
	"github.com/merefield/termcourse/internal/ui"
	"github.com/merefield/termcourse/internal/update"
)

type cliOptions struct {
	apiKey, apiUsername string
	username, password  string
	email               string
	theme, themeFile    string
	lang, command       string
	baseURL             string
	help, version       bool
	anonymous           bool
	emailCode           bool
	browserLogin        bool
}

func Run(argv []string, stdin *os.File, stdout, stderr io.Writer) int {
	// Updating must not depend on the current forum, credentials, or .env.
	if len(argv) > 0 && argv[0] == "update" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		if err := update.Run(ctx, argv[1:], termcourse.CurrentVersion(), stdout, stderr); err != nil {
			fmt.Fprintln(stderr, "termcourse update:", err)
			return 1
		}
		return 0
	}
	options, err := parseArgs(argv)
	// The installer probes the staged binary with --version. Don't read
	// a project's .env for that probe either.
	if err == nil && options.version && !options.help {
		fmt.Fprintf(stdout, "termcourse %s\n", termcourse.CurrentVersion())
		return 0
	}
	config.LoadDotEnv(".env")
	locale := i18n.ResolveLocale(options.lang)
	if err != nil {
		fmt.Fprintln(stderr, err)
		printHelp(stderr, locale)
		return 1
	}
	if options.help {
		printHelp(stdout, locale)
		return 0
	}
	themeFile := first(options.themeFile, os.Getenv("TERMCOURSE_THEME_FILE"))
	catalog, err := theme.Load(themeFile)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if options.command == "themes" {
		if options.theme != "" {
			selected, resolveErr := catalog.Resolve(options.theme)
			if resolveErr != nil {
				fmt.Fprintln(stderr, resolveErr)
				return 1
			}
			ui.WriteThemePreviews(stdout, []theme.Theme{selected}, termcourse.CurrentVersion())
		} else {
			ui.WriteThemePreviews(stdout, catalog.All(), termcourse.CurrentVersion())
		}
		return 0
	}
	selectedTheme, err := resolveTheme(catalog, options)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	baseURL, err := config.NormalizeBaseURL(options.baseURL)
	if err != nil {
		fmt.Fprintln(stderr, i18n.Tr(locale, "cli.errors.missing_url"))
		printHelp(stderr, locale)
		return 1
	}
	uiOptions := ui.Options{
		BaseURL: baseURL, Theme: selectedTheme, Themes: catalog.All(), Locale: locale,
		Version: termcourse.CurrentVersion(), Input: stdin, Output: stdout,
	}
	if options.anonymous {
		client, createErr := discourse.NewClient(baseURL, "", "")
		if createErr != nil {
			fmt.Fprintln(stderr, createErr)
			return 1
		}
		client.SetDebug(os.Getenv("TERMCOURSE_HTTP_DEBUG") == "1")
		uiOptions.Anonymous = true
		return runUI(client, uiOptions, stderr)
	}
	credentials := config.LoadSiteCredentials(baseURL)
	username := first(options.username, credentials.Username, os.Getenv("DISCOURSE_USERNAME"))
	password := first(options.password, credentials.Password, os.Getenv("DISCOURSE_PASSWORD"))
	email := strings.TrimSpace(first(options.email, credentials.Email, os.Getenv("DISCOURSE_EMAIL")))
	authMode := credentials.Auth
	if options.emailCode || options.email != "" || (authMode == "" && email != "") {
		authMode = "email_code"
	}
	apiKey := first(options.apiKey, credentials.APIKey, os.Getenv("DISCOURSE_API_KEY"))
	apiUsername := first(options.apiUsername, credentials.APIUsername, os.Getenv("DISCOURSE_API_USERNAME"))
	haveLoginPair := username != "" && password != ""
	haveAPIPair := apiKey != "" && apiUsername != ""
	debug := os.Getenv("TERMCOURSE_HTTP_DEBUG") == "1"
	if options.browserLogin || (authMode == "" && username == "" && password == "" &&
		apiKey == "" && apiUsername == "" && hasBrowserCredential(baseURL)) {
		authMode = "browser"
	}

	if authMode == "login" && (username == "" || password == "") {
		username, password = promptMissingLogin(stdin, stdout, locale, username, password)
		haveLoginPair = username != "" && password != ""
	}

	var client *discourse.Client
	var current discourse.JSON
	loggedInUsername := ""
	enableLive := false
	var authDiagnostics []string
	record := func(stage, detail string) {
		authDiagnostics = append(authDiagnostics, stage+": "+detail)
	}
	recordError := func(stage string, err error) {
		if err != nil {
			record(stage, authErrorDetail(locale, err))
		}
	}
	tryLogin := func(stage, mfaStage, currentStage string) {
		candidate, createErr := discourse.NewClient(baseURL, "", "")
		if createErr != nil {
			recordError(stage+" client", createErr)
			return
		}
		candidate.SetDebug(debug)
		login, loginErr := candidate.Login(username, password, "", 1)
		if loginErr != nil {
			recordError(stage, loginErr)
			return
		}
		loginStage := stage
		if mfaRequired(login) {
			loginStage = mfaStage
			code, methodID := promptSecondFactor(login, stdout, locale, func(label string, echo promptEcho) string {
				return prompt(stdin, stdout, label, echo)
			})
			if code == "" {
				record(loginStage, "no second-factor code entered")
				return
			}
			login, loginErr = candidate.Login(username, password, code, methodID)
			if loginErr != nil {
				recordError(loginStage, loginErr)
				return
			}
		}
		if detail := discourse.LoginResponseSummary(login); detail != "" {
			record(loginStage, detail)
			return
		}
		currentData, currentErr := candidate.CurrentUser()
		if currentErr != nil {
			recordError(currentStage, currentErr)
			return
		}
		loggedInUsername = nestedUsername(currentData, login)
		if loggedInUsername != "" {
			client, current, enableLive = candidate, currentData, true
		} else {
			record(stage, "no authenticated username returned")
		}
	}
	order := []string{"login", "api"}
	if authMode == "login" || authMode == "api" || authMode == "email_code" || authMode == "browser" {
		order = []string{authMode}
	}
	for _, method := range order {
		switch method {
		case "browser":
			candidate, currentData, loginErr := signInWithBrowser(baseURL, locale, stdout, stderr, debug)
			if loginErr != nil {
				record(i18n.Tr(locale, "cli.browser_login.stage"), loginErr.Error())
				continue
			}
			client, current = candidate, currentData
			loggedInUsername = discourse.String(discourse.Map(current["current_user"])["username"])
		case "email_code":
			candidate, createErr := discourse.NewClient(baseURL, "", "")
			if createErr != nil {
				recordError("email-code client", createErr)
				continue
			}
			candidate.SetDebug(debug)
			currentData, loginErr := signInWithEmailCode(candidate, stdin, stdout, locale, email)
			if loginErr != nil {
				authDiagnostics = append(authDiagnostics, loginErr.Error())
				continue
			}
			client, current, enableLive = candidate, currentData, true
			loggedInUsername = discourse.String(discourse.Map(current["current_user"])["username"])
		case "login":
			if username == "" || password == "" {
				continue
			}
			tryLogin("login", "second-factor login", "login current-user check")
		case "api":
			if apiKey == "" || apiUsername == "" {
				continue
			}
			candidate, createErr := discourse.NewClient(baseURL, apiKey, apiUsername)
			if createErr != nil {
				recordError("API client", createErr)
				continue
			}
			candidate.SetDebug(debug)
			currentData, currentErr := candidate.CurrentUser()
			if currentErr != nil {
				recordError("API current-user check", currentErr)
				continue
			}
			if discourse.Map(currentData["current_user"]) == nil {
				record("API current-user check", "no current user returned")
				continue
			}
			client, current, loggedInUsername = candidate, currentData, apiUsername
		}
		if client != nil {
			break
		}
	}

	if client == nil && !haveLoginPair && !haveAPIPair && authMode != "api" && authMode != "email_code" && authMode != "browser" {
		username, password = promptMissingLogin(stdin, stdout, locale, username, password)
		if username != "" && password != "" {
			tryLogin("interactive login", "interactive second-factor login", "interactive current-user check")
		}
	}
	if client == nil {
		if len(authDiagnostics) == 0 && authMode != "email_code" && (username == "" || password == "") {
			fmt.Fprintln(stderr, i18n.Tr(locale, "cli.auth.missing"))
			fmt.Fprintln(stderr, i18n.Tr(locale, "cli.auth.api"))
			fmt.Fprintln(stderr, i18n.Tr(locale, "cli.auth.login"))
			fmt.Fprintln(stderr, "--email-code", i18n.Tr(locale, "cli.email_login.help"))
			fmt.Fprintln(stderr, "--browser-login", i18n.Tr(locale, "cli.browser_login.help"))
		} else {
			fmt.Fprintln(stderr, i18n.Tr(locale, "cli.errors.login_failed"))
		}
		for _, diagnostic := range authDiagnostics {
			fmt.Fprintln(stderr, diagnostic)
		}
		return 1
	}
	user := discourse.Map(current["current_user"])
	var notificationPosition *int
	if raw, present := user["notification_channel_position"]; present {
		value := discourse.Int(raw)
		notificationPosition = &value
	}
	uiOptions.Username = loggedInUsername
	uiOptions.CurrentUserID = discourse.Int(user["id"])
	uiOptions.NotificationChannelPosition = notificationPosition
	uiOptions.EnableLiveUpdates = enableLive
	return runUI(client, uiOptions, stderr)
}

func runUI(client *discourse.Client, options ui.Options, stderr io.Writer) int {
	application := ui.New(client, options)
	if runErr := application.Run(); runErr != nil {
		fmt.Fprintln(stderr, runErr)
		return 1
	}
	return 0
}

func resolveTheme(catalog theme.Catalog, options cliOptions) (theme.Theme, error) {
	return catalog.Resolve(first(options.theme, os.Getenv("TERMCOURSE_THEME")))
}

func parseArgs(argv []string) (cliOptions, error) {
	var result cliOptions
	for index := 0; index < len(argv); index++ {
		arg := argv[index]
		if arg == "-h" || arg == "--help" {
			result.help = true
			continue
		}
		if arg == "-a" || arg == "--anon" || arg == "--anonymous" {
			result.anonymous = true
			continue
		}
		if arg == "--email-code" {
			result.emailCode = true
			continue
		}
		if arg == "--browser-login" {
			result.browserLogin = true
			continue
		}
		if arg == "--version" {
			result.version = true
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			if arg == "themes" && result.command == "" && result.baseURL == "" {
				result.command = "themes"
				continue
			}
			if result.command == "themes" {
				if result.theme == "" {
					result.theme = arg
					continue
				}
				return result, fmt.Errorf("unexpected theme argument: %s", arg)
			}
			if result.baseURL != "" {
				return result, fmt.Errorf("unexpected argument: %s", arg)
			}
			result.baseURL = arg
			continue
		}
		name, value, hasValue := strings.Cut(arg, "=")
		if !hasValue {
			if index+1 >= len(argv) || strings.HasPrefix(argv[index+1], "-") {
				return result, fmt.Errorf("%s requires a value", name)
			}
			index++
			value = argv[index]
		} else if value == "" {
			return result, fmt.Errorf("%s requires a value", name)
		}
		switch name {
		case "--api-key":
			result.apiKey = value
		case "--api-username":
			result.apiUsername = value
		case "--username":
			result.username = value
		case "--password":
			result.password = value
		case "--email":
			result.email = value
		case "--theme":
			result.theme = value
		case "--theme-file":
			result.themeFile = value
		case "--lang":
			result.lang = value
		default:
			return result, fmt.Errorf("unknown option: %s", name)
		}
	}
	return result, nil
}

func printHelp(out io.Writer, locale string) {
	fmt.Fprintln(out, i18n.Tr(locale, "cli.usage"))
	fmt.Fprintln(out, i18n.Tr(locale, "cli.usage_themes"))
	fmt.Fprintln(out, i18n.Tr(locale, "cli.usage_update"))
	options := [][2]string{
		{"-a, --anon, --anonymous", "cli.help.anonymous"},
		{"--email-code", "cli.email_login.help"}, {"--email ADDRESS", "cli.email_login.email_help"},
		{"--browser-login", "cli.browser_login.help"},
		{"--api-key KEY", "cli.help.api_key"}, {"--api-username USER", "cli.help.api_username"},
		{"--username USER", "cli.help.username"}, {"--password PASS", "cli.help.password"},
		{"--theme NAME", "cli.help.theme"}, {"--theme-file PATH", "cli.help.theme_file"},
		{"--lang LANG", "cli.help.lang"}, {"--version", "cli.help.version"}, {"-h, --help", "cli.help.show"},
	}
	for _, option := range options {
		fmt.Fprintf(out, "  %-24s %s\n", option[0], i18n.Tr(locale, option[1]))
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, i18n.Tr(locale, "cli.help.core_env"))
	env := [][2]string{
		{"DISCOURSE_USERNAME", "Username or email for password login."},
		{"DISCOURSE_PASSWORD", "Password for password login."},
		{"DISCOURSE_EMAIL", i18n.Tr(locale, "cli.email_login.email_help")},
		{"DISCOURSE_API_KEY", "API key for API auth fallback."},
		{"DISCOURSE_API_USERNAME", "Username tied to DISCOURSE_API_KEY."},
		{"TERMCOURSE_CREDENTIALS_FILE", "Credentials YAML path."},
		{"TERMCOURSE_HTTP_DEBUG", "Set to 1 to enable HTTP/auth debug logs."},
		{"TERMCOURSE_DEBUG", "Set to 1 to enable UI debug logs."},
		{"TERMCOURSE_LINKS", "Set to 0 to disable clickable links."},
		{"TERMCOURSE_MOUSE", "Set to 0 to disable mouse clicks and wheel input."},
		{"TERMCOURSE_THEME", "Theme: default|slate|fairground|rust|hacker."},
		{"TERMCOURSE_LANG", i18n.Tr(locale, "cli.env.lang")},
		{"TERMCOURSE_COLOR_MODE", "UI colors: auto|truecolor|256|16."},
		{"TERMCOURSE_THEME_FILE", "Theme YAML path."},
		{"TERMCOURSE_IMAGES", "Set to 0 to disable image previews."},
		{"TERMCOURSE_IMAGE_PROTOCOL", "Inline images: auto|kitty|symbols."},
		{"TERMCOURSE_IMAGE_BACKEND", "Image backend: auto|chafa|viu|off."},
		{"TERMCOURSE_IMAGE_MODE", "Symbol mode: compat|balanced (default)|high."},
		{"TERMCOURSE_IMAGE_COLORS", "Image colors: auto|none|16|240|256|full."},
		{"TERMCOURSE_IMAGE_COLUMNS", "Image preview width (default 48)."},
		{"TERMCOURSE_IMAGE_LINES", "Image preview height (default 6)."},
		{"TERMCOURSE_IMAGE_DEBUG", "Set to 1 for image diagnostics."},
		{"TERMCOURSE_IMAGE_QUALITY_FILTER", "Set to 0 to allow noisy previews."},
		{"TERMCOURSE_IMAGE_MAX_BYTES", "Image download limit (default 5242880)."},
		{"TERMCOURSE_TICK_MS", "Input/resize poll interval (default 100)."},
		{"TERMCOURSE_EMOJI", "Set to 0 to disable emoji substitutions."},
	}
	for _, item := range env {
		fmt.Fprintf(out, "  %-28s %s\n", item[0], item[1])
	}
}

func promptMissingLogin(in *os.File, out io.Writer, locale, username, password string) (string, string) {
	if username == "" {
		username = prompt(in, out, i18n.Tr(locale, "cli.auth.username"), promptPlain)
	}
	if password == "" {
		password = prompt(in, out, i18n.Tr(locale, "cli.auth.password"), promptHidden)
	}
	return strings.TrimSpace(username), password
}

func mfaRequired(login discourse.JSON) bool {
	if login == nil {
		return false
	}
	if discourse.Bool(login["second_factor_required"]) || discourse.Bool(login["requires_second_factor"]) {
		return true
	}
	if value := login["second_factor"]; value != nil {
		switch typed := value.(type) {
		case bool:
			if typed {
				return true
			}
		case string:
			if strings.TrimSpace(typed) != "" {
				return true
			}
		case []any:
			if len(typed) > 0 {
				return true
			}
		case map[string]any:
			if len(typed) > 0 {
				return true
			}
		}
	}
	if len(discourse.Slice(login["second_factor_methods"])) > 0 || discourse.String(login["reason"]) == "invalid_second_factor_method" {
		return true
	}
	message := strings.ToLower(discourse.String(login["error"]))
	return strings.Contains(message, "second factor") || strings.Contains(message, "two factor")
}

func promptSecondFactor(login discourse.JSON, out io.Writer, locale string, ask func(string, promptEcho) string) (string, int) {
	method := chooseMFAMethod(login, out, locale, ask)
	label := "cli.auth.two_factor"
	echo := promptHidden
	if method == 1 {
		echo = promptDots
	}
	if method == 2 {
		label = "cli.auth.backup_code"
	}
	return ask(i18n.Tr(locale, label), echo), method
}

func chooseMFAMethod(login discourse.JSON, out io.Writer, locale string, ask func(string, promptEcho) string) int {
	if methods := discourse.Slice(login["second_factor_methods"]); len(methods) > 0 {
		return discourse.Int(methods[0])
	}
	totp := discourse.Bool(login["totp_enabled"])
	backup := discourse.Bool(login["backup_enabled"]) || discourse.Bool(login["backup_codes_enabled"])
	if totp && !backup {
		return 1
	}
	if backup && !totp {
		return 2
	}
	if totp && backup {
		fmt.Fprintf(out, "%s\n  1. %s\n  2. %s\n", i18n.Tr(locale, "cli.auth.choose_2fa"), i18n.Tr(locale, "cli.auth.totp"), i18n.Tr(locale, "cli.auth.backup"))
		value := ask(">", promptPlain)
		if number, _ := strconv.Atoi(value); number == 2 {
			return 2
		}
	}
	return 1
}

func nestedUsername(current, login discourse.JSON) string {
	if currentUser := discourse.Map(current["current_user"]); currentUser != nil {
		return discourse.String(currentUser["username"])
	}
	if user := discourse.Map(login["user"]); user != nil {
		return discourse.String(user["username"])
	}
	if user := discourse.Map(login["current_user"]); user != nil {
		return discourse.String(user["username"])
	}
	return discourse.String(login["username"])
}

func first(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
