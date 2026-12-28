//go:build !windows

package ritual

import "image"

func CaptureForegroundClient() (*image.RGBA, int, int, bool) {
	return nil, 0, 0, false
}
