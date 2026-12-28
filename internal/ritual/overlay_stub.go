//go:build !windows

package ritual

// Badge describes one overlay pill drawn over a matched Ritual grid cell.
type Badge struct {
	X, Y      int
	CellW     int
	CellH     int
	Text      string
	Dimmed    bool
	HighValue bool
	Ambiguous bool
}

// Overlay is a no-op stub on non-Windows platforms.
type Overlay struct{}

func NewOverlay() (*Overlay, error)                    { return &Overlay{}, nil }
func (o *Overlay) ShowPositions(_, _, _, _ int, _ []Badge) {}
func (o *Overlay) Hide()                               {}
func (o *Overlay) Close()                              {}
