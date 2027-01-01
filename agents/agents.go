// Package agents embeds the files that rhap setup installs.
package agents

import "embed"

//go:embed hooks.json claude codex skills
var Files embed.FS
