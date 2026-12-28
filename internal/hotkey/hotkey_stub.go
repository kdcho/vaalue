//go:build !windows

package hotkey

// Listener is a no-op stub on non-Windows platforms.
type Listener struct{}

func Start(_ string, _, _ bool, _ func(string, int, int)) (*Listener, error) {
	return &Listener{}, nil
}

func (l *Listener) Update(_ string, _, _ bool)        {}
func (l *Listener) UpdateHideout(_ string, _, _ bool) {}
func (l *Listener) SetRitualHandler(_ func())         {}
func (l *Listener) UpdateRitual(_ string, _ bool)     {}
func (l *Listener) Close()                            {}
func IsPoE2Foreground() bool                   { return false }
