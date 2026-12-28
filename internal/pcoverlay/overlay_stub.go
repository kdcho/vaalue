//go:build !windows

package pcoverlay

import (
	"io/fs"

	"github.com/kdcho/vaalue/internal/pricecheck"
)

// Overlay is a no-op stub on non-Windows platforms.
type Overlay struct{}

func New(_ fs.FS, _ Callbacks) (*Overlay, error)                                     { return &Overlay{}, nil }
func (o *Overlay) UpdateSettings(_ bool, _, _ int, _, _ string, _ bool)               {}
func (o *Overlay) Show(_ pricecheck.PreparedCheck, _, _ int, _ bool)                 {}
func (o *Overlay) Hide()                                                             {}
func (o *Overlay) SetPinned(_ bool)                                                  {}
func (o *Overlay) SetExpanded(_ bool)                                                {}
func (o *Overlay) Close()                                                            {}
