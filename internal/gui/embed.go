package gui

import "embed"

// FrontendAssets holds the embedded vanilla HTML/CSS/JS desktop UI.
//
//go:embed all:frontend
var FrontendAssets embed.FS
