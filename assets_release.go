//go:build mindoc_release

package main

import (
	"embed"

	"github.com/mindoc-org/mindoc/internal/upgrade"
)

// The release archive replaces only the executable, never live themes or app.conf.
// Build this tag from a clean checkout. Never embed the deployment's uploads directory.
//
//go:embed static views conf/lang conf/app.conf.example lib/jieba lib/time/zoneinfo.zip
var assets embed.FS

func init() {
	upgrade.Defaults = assets
}
