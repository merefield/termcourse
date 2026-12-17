package termcourse

import "embed"

// ReleaseInstallers contains the reviewed installers shipped with this build.
// The updater downloads release archives, never remote shell or PowerShell code.
//
//go:embed install-release.sh install-release.ps1
var ReleaseInstallers embed.FS
