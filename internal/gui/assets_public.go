package gui

import "io/fs"

// Assets returns the embedded frontend filesystem for public builds.
func Assets() (fs.FS, error) {
	return fs.Sub(FrontendAssets, "frontend")
}
