//go:build !windows

package tradebrowser

import (
	"fmt"
	"net/http"
)

// Browser is a stub on non-Windows platforms where WebView2 is unavailable.
type Browser struct{}

// New returns an error on non-Windows platforms.
func New(_ Options) (*Browser, error) {
	return nil, fmt.Errorf("built-in WebView2 trade browser is only supported on Windows")
}

// SignedIn always reports false on non-Windows stubs.
func (b *Browser) SignedIn() bool { return false }

// Open is a no-op on non-Windows stubs.
func (b *Browser) Open() {}

// SignOut is a no-op on non-Windows stubs.
func (b *Browser) SignOut() error { return nil }

// RoundTrip returns an error on non-Windows stubs.
func (b *Browser) RoundTrip(_ *http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("built-in WebView2 trade browser is only supported on Windows")
}

// Close is a no-op on non-Windows stubs.
func (b *Browser) Close() {}
