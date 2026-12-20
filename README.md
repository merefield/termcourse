> [!NOTE]
> We don’t accept pull requests. To report a problem or request a feature, please [open a GitHub issue](https://github.com/merefield/termcourse/issues/new).

# termcourse

[![Latest release](https://img.shields.io/github/v/release/merefield/termcourse?display_name=tag&sort=semver&label=release)](https://github.com/merefield/termcourse/releases/latest)
[![CI](https://github.com/merefield/termcourse/actions/workflows/ci.yml/badge.svg)](https://github.com/merefield/termcourse/actions/workflows/ci.yml)
[![Go version](https://img.shields.io/github/go-mod/go-version/merefield/termcourse)](go.mod)
[![License](https://img.shields.io/github/license/merefield/termcourse)](LICENSE)

Termcourse is a terminal client for browsing and posting on Discourse forums.

## Features

- Browse Latest, Unread, Private Messages, Hot, New, and Top topic lists.
- Browse and search public forums without signing in with [anonymous mode](#browse-without-signing-in).
- Cycle Top periods: daily, weekly, monthly, quarterly, and yearly.
- Rounded, paginated compact/category/stats topic-list layouts, including PM-specific users/replies columns.
- Read complete topics with lazy post-stream loading, scrolling, read-state updates, and a progress footer.
- Create topics, select categories, reply to topics or posts, and like/unlike posts.
- Search posts and open the matching post context.
- Browse/filter notifications and jump to their topic/post.
- Consistent rounded main panes in every view, with headers sharing the main background and subdued backgrounds for editable fields. Search entry stays in the header above the results pane.
- Persistent folder tabs above each screen panel: Topics, Search, Notifications, and Compose. Open topics and images remain within the destination that led to them.
- A contextual second rail for topic/notification filters plus search and composition stages, with one spacer row below the masthead.
- Theme-colored folder rails and responsive, clickable footer controls for screen-specific hotkeys, with pointer-hover highlighting and the active theme anchored at bottom right.
- Mouse-clickable tabs, footer controls, and rows plus wheel scrolling, with keyboard navigation retained throughout.
- Cookie login with username/password, TOTP, or backup codes.
- Passwordless cookie login with a one-time code sent by email.
- API-key fallback for sites where browser login is unsuitable.
- MessageBus list/topic updates, notification and PM badges, resume positions, and watchdog recovery for cookie sessions.
- Inline multiline composer with cursor movement, line breaks, character validation, submit/cancel controls.
- Built-in UI translations in 17 languages.
- Built-in `default`, `slate`, `fairground`, `rust`, and `hacker` themes plus YAML overrides.
- Truecolor, 256-color, and 16-color output.
- GFM Markdown rendering (including lists, quotes, code, tasks, and tables), OSC8 links, emoji substitution, and ANSI/grapheme-aware sizing.
- Discourse quotes with author attribution and a tinted block, including when only the server-rendered post is available.
- High-quality inline/fullscreen images through Kitty Unicode placements, with colored `chafa` symbols (or `viu`) as the portable fallback and explicit size/quality limits.
- Incremental screen repainting and resize-responsive layouts, with a versioned branded masthead, wide-terminal logo, rounded titled panels, and themed block gauges.
- Rate-limit errors show the server-provided retry duration and local deadline when available, and explicitly identify untimed responses.

## Install and run

### Prebuilt release (recommended)

On Linux or macOS, the release installer selects the archive for the current operating system and architecture, verifies its SHA-256 checksum, checks the binary's reported version, and installs it as `/usr/local/bin/termcourse`:

```sh
curl -fsSL https://raw.githubusercontent.com/merefield/termcourse/master/install-release.sh | sh
```

The installer requires `curl` or `wget`, `tar`, and either `sha256sum` (Linux) or `shasum` (macOS). It uses `sudo` only when the destination is not writable. For a user-local installation that does not require `sudo`:

```sh
curl -fsSL https://raw.githubusercontent.com/merefield/termcourse/master/install-release.sh |
  TERMCOURSE_BIN_DIR="$HOME/.local/bin" sh
```

Ensure `$HOME/.local/bin` is on `PATH` when using that location. To install a particular release reproducibly, replace `vX.Y.Z` with a tag from [Releases](https://github.com/merefield/termcourse/releases):

```sh
release_tag=vX.Y.Z
curl -fsSL https://raw.githubusercontent.com/merefield/termcourse/master/install-release.sh |
  sh -s -- --version "$release_tag"
```

On Windows, download and inspect the PowerShell installer, then run it for the current process without changing the machine-wide execution policy:

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/merefield/termcourse/master/install-release.ps1 -OutFile install-release.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File .\install-release.ps1
```

The Unix installer supports `--help`, `--version TAG`, and `--bin-dir DIR`; the PowerShell installer accepts `-Version`, `-BinDir`, and `-Repository`. Both also support the corresponding `TERMCOURSE_*` environment variables.

The Windows installer defaults to `%LOCALAPPDATA%\Programs\termcourse\bin` and reports when that directory must be added to `PATH`.

Prebuilt releases do not require Go. Go 1.27 builds require macOS 13 (Ventura) or newer on macOS. Each [GitHub Release](https://github.com/merefield/termcourse/releases) contains these assets:

| Operating system | Architectures | Archive | Installation |
| --- | --- | --- | --- |
| Linux | AMD64, ARM64 | `.tar.gz` | Installer or manual |
| macOS | Intel (AMD64), Apple Silicon (ARM64) | `.tar.gz` | Installer or manual |
| Windows | AMD64, ARM64 | `.zip` | Installer or manual |

For a manual installation, verify the selected archive against the release's `checksums.txt`, extract `termcourse` (or `termcourse.exe` on Windows), and place it on `PATH`.

Run Termcourse with the hostname or URL of any Discourse site:

```sh
termcourse meta.discourse.org
```

If no credentials are configured, Termcourse prompts for the missing username and password. Password input is hidden. Confirm the installed release at any time with `termcourse --version`.

### Browse without signing in

Use `-a`, `--anon`, or `--anonymous` before or after the hostname to start a read-only session:

```sh
termcourse -a meta.discourse.org
```

Anonymous mode skips sign-in and ignores saved credentials, environment credentials, and credentials supplied on the command line. You can browse Latest, Hot, and Top, read public topics, and search. The forum's guest permissions determine which content is available.

Run Termcourse without these flags to sign in for posting, likes, private messages, notifications, personalised topic lists, read tracking, and realtime updates.

### Install with Go

Go 1.27.5 or newer is required when installing from source. `go install` compiles Termcourse locally:

```sh
go install github.com/merefield/termcourse/cmd/termcourse@latest
termcourse meta.discourse.org
```

If the shell cannot find `termcourse`, add the Go binary directory to `PATH`. `go install` uses `GOBIN` when configured and otherwise uses `$(go env GOPATH)/bin`:

```sh
export PATH="$(go env GOPATH)/bin:$PATH"
```

### Build from a checkout

```sh
git clone https://github.com/merefield/termcourse.git
cd termcourse
make build
./termcourse meta.discourse.org
```

`make build` creates `./termcourse` in the repository root. Without `make`, use `go build -o ./termcourse ./cmd/termcourse`. You can also run directly from a checkout without keeping a binary:

```sh
go run ./cmd/termcourse meta.discourse.org
```

`make install` is also available and honours `DESTDIR` and `PREFIX`:

```sh
make install PREFIX="$HOME/.local"
```

For repeat use, credentials can be supplied in `.env` or the host-mapped credentials file described under [Configuration](#configuration). The examples below use an installed `termcourse`; replace it with `./termcourse` when running a binary built in the repository. Username/password login enables realtime MessageBus updates:

```sh
DISCOURSE_USERNAME="you@example.com" \
DISCOURSE_PASSWORD="your_password" \
termcourse --theme slate --lang fr https://your.discourse.host
```

### Sign in with an emailed code

On forums that enable local login via code, run `termcourse --email-code forum.example`. Enter your account email address, then paste the six-digit code from your inbox and press Enter. Termcourse will also prompt for TOTP or a backup code if the forum requests it. Email and authenticator code prompts display a dot for each digit. Password and backup code prompts hide all input.

Provide the address with `--email you@example.com`, set `DISCOURSE_EMAIL` in `.env`, or configure it for a forum in `credentials.yml`:

```yaml
sites:
  forum.example:
    auth: email_code
    email: you@example.com
```

Use `email_env` with an environment variable name to look up a forum’s address. A forum entry with `auth: email_code` prompts for the address whenever no configured address is available.

### Sign in through a browser

Use browser sign-in on forums that offer Discourse device approval, including forums that use an external sign-in provider. Replace `forum.example` with your forum’s hostname.

```sh
termcourse --browser-login forum.example
```

1. Open the URL printed by Termcourse on your phone or computer. You can do this while Termcourse runs over SSH on a headless server.
2. Sign in using the forum’s usual browser login.
3. Enter the code shown in the terminal and approve Termcourse on the forum page. Leave the terminal running while you approve the request.

Termcourse saves the forum-issued User API Key in its per-user configuration directory. Run the same command again to reuse it. A plain `termcourse forum.example` also reuses it when you have no other credentials or sign-in method configured. If the key expires or is revoked, repeat the approval. You can revoke Termcourse’s access from **Preferences → Apps** on the forum.

The forum controls who can authorize an app and what permissions it can grant. Browser sign-in requests permission to make read and write requests and to verify your signed-in account. It uses the forum’s HTTP API features. If the forum cannot grant the key, anonymous mode is available for reading public topics.

To select browser sign-in for a forum in `credentials.yml`, use

```yaml
sites:
  forum.example:
    auth: browser
```

### API-key login

```sh
DISCOURSE_API_KEY="your_key" \
DISCOURSE_API_USERNAME="your_username" \
termcourse --theme fairground https://your.discourse.host
```

List the built-in and configured themes, or preview one theme:

```sh
termcourse themes
termcourse themes hacker
```

A local `.env` is loaded automatically. CLI credentials override host credentials from YAML, which override generic environment variables. Choose email-code sign-in with `--email-code`, `--email`, or a host entry with `auth: email_code`. A configured email address selects code sign-in when there is no host authentication mode. If both password and API pairs exist, password login is tried first unless the host entry selects `auth: api`.

For contributors, `make check` runs formatting validation, vet, race-enabled Go tests, installer integration tests, and a local build.

## Update an existing installation

**On v0.9.4 or earlier?** Repeat your [original installation method](#install-and-run) once to get the update command.

Run these commands from your shell:

```sh
termcourse update --check   # compare against the latest stable GitHub release
termcourse update           # install it if newer
```

No forum address, credentials or running session are needed. Updates are opt-in: there is no check at startup. `--check` does not download an archive or change anything.

The updater follows symlinks and keeps the executable’s name and location. Release binaries use their bundled installer and verify the archive’s SHA-256 checksum and the new binary’s version before replacement. The usual installer prerequisites apply, including a possible `sudo` prompt for protected Unix directories. On Windows the installer runs in a separate PowerShell process. Tagged `go install` builds use your Go toolchain to stage and verify the selected version instead. Restart any open Termcourse sessions to use the update.

For a checkout build, update the checkout and rebuild. Use your package manager for managed installations. The updater leaves local builds and recognised package-manager paths alone and never downgrades.

## Releases and versioning

[`VERSION`](VERSION) is the maintained release-version source of truth. Go embeds it for local builds, tagged module installs can report their module version, and GoReleaser injects the validated tag into release binaries. `termcourse --version` and the wide masthead subtitle use the same resolved build version. Untagged development builds append their embedded commit and dirty state to the maintained version.

[GoReleaser](.goreleaser.yaml) builds static Linux, macOS, and Windows archives for AMD64 and ARM64, plus `checksums.txt`. Test the configuration locally without publishing:

```sh
goreleaser release --snapshot --clean --skip=publish
```

Pushing a semantic-version tag that matches [`VERSION`](VERSION) runs [the release workflow](.github/workflows/release.yml). It validates the tag syntax and source version, confirms the tagged commit is reachable from `master`, runs the complete cross-platform check suite, verifies that the tag did not move between validation and publication, and then creates the GitHub Release. No package manager, container registry, or announcement publisher is configured.

For a new release, update `VERSION` in the release PR, merge it, then create and push the matching `vX.Y.Z` tag from that merge commit. Do not maintain the release number in any other source or workflow file.

An existing unpublished tag containing the release configuration can also be published explicitly with `gh workflow run release.yml --ref master -f tag=TAG`.

## Migrating from the Ruby version

The Go version is a replacement rather than a separately configured application. Existing `.env` files, generic Discourse credential variables, and host entries in `credentials.yml` remain compatible. Authentication precedence is unchanged, so most users can replace `bundle exec bin/termcourse HOST` with `termcourse HOST` and keep their credentials as they are.

Be mindful of these differences:

- Ruby, Bundler, and the gem bundle are no longer required. The Go build produces one `termcourse` executable; use `termcourse` for an installed binary or `./termcourse` for one built in the repository.
- `./theme.yml` is no longer discovered automatically. Move it to the platform user configuration directory (`~/.config/termcourse/theme.yml` on Linux), set `TERMCOURSE_THEME_FILE`, or pass `--theme-file PATH`. This prevents the active theme changing with the launch directory.
- Existing theme names, all 12 color fields, partial overrides, and the legacy top-level theme-map YAML format remain supported. The newer format can also contain `theme: NAME` and a `themes:` map. Remove or leave `TERMCOURSE_THEME` blank if the file's `theme:` selection should take effect.
- Theme files are now checked strictly. Unknown fields, invalid colors, unreadable explicitly selected files, and unknown themes stop startup with an explanatory error instead of being silently ignored or replaced with the default theme.
- If an old `.env` contains `TERMCOURSE_IMAGE_MODE=stable`, replace it with `balanced`. The supported values are `compat`, `balanced`, and `high`.
- The default symbol-thumbnail size changed from 14 lines to 48 columns by 6 lines. Existing explicit `TERMCOURSE_IMAGE_LINES` values still work; use `TERMCOURSE_IMAGE_COLUMNS` to set the width.
- Automatic color handling detects terminal capabilities. On macOS 26 or newer, local Apple Terminal profiles advertising `xterm-256color` use true colour unless explicit colour preferences, SSH, or a terminal multiplexer prevent the override. `TERMCOURSE_COLOR_MODE=truecolor`, `256`, or `16` still forces a specific mode. Panel backgrounds survive nested text styles; a custom theme's `background` fills the complete screen while preserving highlights and header colours. `background: none` retains the terminal profile background.
- New optional controls include `TERMCOURSE_MOUSE`, `TERMCOURSE_IMAGE_PROTOCOL`, and `TERMCOURSE_IMAGE_COLUMNS`. They require no migration because their defaults preserve automatic behaviour.

There is no new monolithic Go configuration file. Configuration remains split between environment variables, credentials YAML, and theme YAML, and no effective Ruby theme color or authentication option has been removed.

## Configuration

The program looks for host credentials in:

1. `TERMCOURSE_CREDENTIALS_FILE`
2. `./credentials.yml`
3. `~/.config/termcourse/credentials.yml`

See [credentials.example.yml](credentials.example.yml) and [.env.example](.env.example).

Theme selection uses the first available value:

1. `--theme NAME`
2. `TERMCOURSE_THEME`
3. The `theme:` value in the theme file
4. `default`

The five built-in themes are `default`, `slate`, `fairground`, `rust`, and `hacker`; they work without any files. Theme files are loaded from `--theme-file PATH`, then `TERMCOURSE_THEME_FILE`, then the platform user configuration directory (`~/.config/termcourse/theme.yml` on Linux). The launch directory is deliberately not consulted.

See [theme.example.yml](theme.example.yml) for partial built-in overrides and custom themes. Supported keys are `primary`, `background`, `highlighted`, `highlighted_text`, `borders`, `bar_backgrounds`, `separators`, `list_numbers`, `list_text`, `post_username`, `list_meta`, and `accent`. Colors accept `#rrggbb`, indexes `0`–`255`, `black`, `white`, `red`, `green`, `blue`, `yellow`, `cyan`, `magenta`, `gray`/`grey`, or `none`. Invalid fields, colors, files, and theme names produce actionable errors.

Headers and main panes use `background`; headers with no content are omitted and their title moves to the main pane border. `bar_backgrounds` continues to style progress bars. Editable fields use a subdued tint derived from the theme.

### Language

Termcourse includes 16 languages with 17 locale options:

| Language | Code |
| --- | --- |
| English | `en` (`en-GB` and other English variants also work) |
| French | `fr` |
| German | `de` |
| Spanish | `es` |
| Dutch | `nl` |
| Italian | `it` |
| Russian | `ru` |
| Japanese | `ja` |
| Chinese (Simplified) | `zh-Hans` |
| Swedish | `sv` |
| Norwegian (Bokmål) | `nb` |
| Turkish | `tr` |
| Estonian | `et` |
| Finnish | `fi` |
| Portuguese (Brazil) | `pt-BR` |
| Portuguese (Portugal) | `pt-PT` |
| Danish | `da` |

Select the interface language with `--lang`, then `TERMCOURSE_LANG`, then the system locale (`LC_ALL`, `LC_MESSAGES`, `LANG`, in that order). Unsupported values fall back to English. BCP 47 regional tags and POSIX locale names such as `ja-JP`, `fr_CA.UTF-8`, and `pt_PT.UTF-8` match the appropriate catalogue. `no` and `no-NO` select Norwegian Bokmål; `zh-CN` selects Simplified Chinese. Bare `pt` selects Brazilian Portuguese, while `pt-PT`, `pt-AO`, and `pt-MZ` select European Portuguese.

```sh
termcourse --lang ja https://your.discourse.host
TERMCOURSE_LANG=pt-PT termcourse https://your.discourse.host
```

Translations are embedded in the binary, so no language pack or download is needed. Locale selection covers the existing CLI prompts and interface catalogue; forum posts, usernames, theme names, protocol identifiers, and server-provided errors stay in their original form. Keyboard shortcuts remain the same. Maintain translations in `internal/i18n/locales/<code>.yml`, preserving `%{name}` placeholders and shortcut keys.

### Image rendering

Click a post image preview (or press `x`) to expand it. Click anywhere in the fullscreen image box (or press `x` or Escape) to return to the same post.

With `TERMCOURSE_IMAGE_PROTOCOL=auto`, Termcourse probes for Kitty graphics support and uses Unicode virtual placements when available in truecolor mode. This gives inline thumbnails that remain part of the terminal cell layout, plus resize-responsive fullscreen images. Kitty commands are passed through tmux and GNU Screen automatically.

When Kitty is unavailable, Termcourse uses `chafa` for colored symbol rendering and can use Sixel for fullscreen output on compatible terminals. If `chafa` is not installed, `viu` is the secondary fallback. These programs are optional external tools and must be available on `PATH`; image-free operation needs no external image-rendering tool.

Use `TERMCOURSE_IMAGE_PROTOCOL=kitty` to force Kitty or `TERMCOURSE_IMAGE_PROTOCOL=symbols` to disable it. `TERMCOURSE_IMAGE_BACKEND` selects the fallback tool. Image downloads retain the active Discourse authentication and are constrained by the configured byte, pixel, and terminal-cell limits.

### Environment

| Variable | Purpose |
| --- | --- |
| `DISCOURSE_USERNAME`, `DISCOURSE_PASSWORD` | Cookie login credentials. |
| `DISCOURSE_EMAIL` | Default email address for email-code sign-in. |
| `DISCOURSE_API_KEY`, `DISCOURSE_API_USERNAME` | API authentication fallback. |
| `TERMCOURSE_CREDENTIALS_FILE` | Credentials YAML override. |
| `TERMCOURSE_THEME`, `TERMCOURSE_THEME_FILE` | Theme name/file; overridden by `--theme` and `--theme-file`. |
| `TERMCOURSE_LANG` | Interface language from [Language](#language); then `LC_ALL`, `LC_MESSAGES`, `LANG`. |
| `TERMCOURSE_COLOR_MODE` | `auto`, `truecolor`, `256`, or `16`; auto detects output capabilities. |
| `TERMCOURSE_LINKS`, `TERMCOURSE_EMOJI` | Set to `0` to disable. |
| `TERMCOURSE_MOUSE` | Set to `0` to disable click/wheel capture and retain ordinary terminal text selection. |
| `TERMCOURSE_IMAGES` | Set to `0` to disable previews. |
| `TERMCOURSE_IMAGE_PROTOCOL` | `auto`, `kitty`, or `symbols`; auto probes Kitty and falls back safely. |
| `TERMCOURSE_IMAGE_BACKEND` | `auto`, `chafa`, `viu`, or `off`. |
| `TERMCOURSE_IMAGE_MODE` | `compat`, `balanced` (default), or `high` for symbol fallback. |
| `TERMCOURSE_IMAGE_COLORS` | `auto`, `none`, `16`, `240`, `256`, or `full`. |
| `TERMCOURSE_IMAGE_COLUMNS`, `TERMCOURSE_IMAGE_LINES` | Maximum thumbnail size, defaults 48×6 cells. |
| `TERMCOURSE_IMAGE_MAX_BYTES` | Per-image limit, default 5,242,880. |
| `TERMCOURSE_IMAGE_QUALITY_FILTER` | Set to `0` to allow noisy previews. |
| `TERMCOURSE_TICK_MS` | Input/resize poll interval, default 100ms. |
| `TERMCOURSE_HTTP_DEBUG` | Set to `1` for request status, timing, retry, and rate-limit diagnostics. |
| `TERMCOURSE_DEBUG`, `TERMCOURSE_IMAGE_DEBUG` | Set to `1` for UI/MessageBus or image diagnostics. |

## Controls

Global navigation:

- `t` cycles through the built-in and configured themes; the footer button is also available while typing.
- `Tab` and `Shift+Tab` cycle through the available first-row destinations. In anonymous mode these are Topics and Search.
- Click the Termcourse logo to return to Topics → Latest.
- Click a primary or contextual folder tab to select it.
- Click a responsive footer button or use its displayed keyboard shortcut.
- Click a post or row to select it; click a selected list row again to open it.
- Web links always show their destination address, including named Markdown links and links in tables. On a local Mac, left-click a link to open it in the default browser without selecting its post. Other platforms and SSH sessions use the terminal’s hyperlink gesture (usually Cmd-click or Ctrl-click). `TERMCOURSE_LINKS=0` disables clickable links while keeping addresses visible.
- The mouse wheel moves through lists.
- Hold the terminal's mouse-bypass modifier (commonly Shift) for text selection, or set `TERMCOURSE_MOUSE=0`.
- Navigation is visibly locked while editing topic titles and post bodies so an accidental click cannot discard a draft; the transient search query remains navigable.

Topic list:

- Arrows move; Enter or `1`–`0` opens.
- `c` creates, `n` opens notifications, `s` searches.
- `f` cycles filters; `p` cycles Top periods.
- `g` refreshes; `q` or Escape quits.

Topic view:

- Use Up/Down or the mouse wheel to move between posts. The expanded post is shown in full when it fits. Use Left/Right to scroll longer posts.
- Click the read-progress track to jump to the corresponding position in the complete topic.
- When signed in, click a post’s heart or like count to toggle your like. Press `l` to toggle the selected post’s like.
- `r` replies to the topic; `p` replies to the post.
- `s` searches; `n` opens notifications; `x` opens an image.
- Escape/Backspace goes back; `q` quits.

Fullscreen image:

- `x` or Escape closes the image and restores the topic view.
- Kitty fullscreen images redraw at the new terminal dimensions when the terminal is resized.

Composer:

- Enter adds a line; arrows move; Backspace deletes.
- Ctrl+D submits; Escape cancels.

Notifications and search use arrows, Enter to open, Escape to return, and `q` to quit. Notifications use `f` to cycle filters; search results use `n` to open notifications.

## Authentication notes

Realtime updates use the cookie session established by password or email-code login. API-key mode supports HTTP features. Both cookie login flows prompt for TOTP or backup codes when the server requests a second factor.

## Rate limits and diagnostics

For Discourse rate-limit responses, Termcourse prefers the HTTP `Retry-After` value and falls back to JSON `extras.wait_seconds` or `extras.time_left`. The error panel shows a countdown and local retry time when possible. It says explicitly when the server reports that retry is already available or when the server provides no timing information; Termcourse does not invent an unreliable delay.

Set `TERMCOURSE_DEBUG=1` to include the server's `Discourse-Rate-Limit-Error-Code` in the error panel. More detail is available through these opt-in logs in the system temporary directory:

| Variable | Log file |
| --- | --- |
| `TERMCOURSE_HTTP_DEBUG=1` | `termcourse_http_debug.txt` |
| `TERMCOURSE_DEBUG=1` | `termcourse_debug.txt` |
| `TERMCOURSE_IMAGE_DEBUG=1` | `termcourse_image_debug.txt` |

On Linux the system temporary directory is normally `/tmp`, unless `TMPDIR` selects another location. HTTP diagnostics include response status, request duration, `Retry-After`, and the Discourse limiter code; credentials and response bodies are not logged.

## Startup animation

The full-screen terminal randomly chooses one of three TERMCOURSE entrances:

- The block logo slides in from the right.
- A dot blinks three times, then advances as the name is typed letter by letter.
- Ten random characters shuffle and resolve into the name in a random order.

Each uses the same full-width block lettering at the vertical centre, then shrinks into the masthead before the interface appears. Initial forum data loads during the roughly two-to-three-second animation. Press any key, paste, or left-click to skip; `q` or Ctrl+C quits. Terminals smaller than 68 columns or eight rows open directly. Help, version output, and theme previews do not animate.

## Implementation

The [Duplication ratchet](tools/duplication/README.md) checks production Go code for copy-paste regressions. Normalised matches and test duplication are reported for review.

The Security workflow scans reachable Go standard-library and dependency vulnerabilities on PRs, pushes to master, weekly, and manual dispatch. It pins `govulncheck` to v1.9.0 and disables automatic toolchain switching to scan the Go version in `go.mod`. Advisory-service failures fail the check. The scan currently covers the Linux build; it adds no application startup work or runtime dependency. Repeat locally with:

```sh
GOTOOLCHAIN=go1.27.5 go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...
```

The interface runs on the current Charm v2 stack. Bubble Tea owns raw mode, the alternate screen, synchronized incremental rendering, resize events, cursor state, terminal queries, color downsampling, window metadata, and supported native progress metadata. Bubbles supplies the themed single-line editor and multiline composer, including bracketed paste, word navigation, soft wrapping, cursor behavior, and viewport scrolling. Lip Gloss v2 provides pure theme/layout styles, while Glamour v2/Goldmark renders GFM and `x/ansi` provides ANSI-safe grapheme measurement, truncation, Kitty graphics encoding, capability responses, and virtual image placement. `x/term` remains limited to pre-TUI password input, terminal detection, and sizing fallback.

The Discourse MessageBus client remains protocol-specific because MessageBus uses chunk-framed HTTP long polling rather than WebSockets. Its lifecycle and resume semantics remain domain code, while terminal I/O is delegated to Bubble Tea.

## License

Termcourse is available under the [MIT License](LICENSE). See [COPYRIGHT](COPYRIGHT)
for the copyright notice.
