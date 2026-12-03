package piano

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestFullKeyboardBindingsReachEveryNote(t *testing.T) {
	seen := make(map[uint8]bool)
	for i := Low; i <= High; i++ {
		label, shift := (View{}).Shortcut(uint8(i))
		got, ok := (View{}).Pitch(label, shift)
		if !ok || got != uint8(i) || seen[got] {
			t.Fatalf("pitch %d from %q shift=%t: %d, %v", i, label, shift, got, ok)
		}
		seen[got] = true
	}
}

func TestLocalKeyHitPrefersBlackAndClampsRange(t *testing.T) {
	bounds := gfx.Rect{X: 16, Y: 100, Width: 628, Height: 140}
	k := Layout(bounds, View{Octave: 4, Octaves: 1})
	b := k.Keys[61-Low].Rect
	x := b.X + b.Width*.75
	for _, c := range []struct {
		label string
		x, y  float32
		pitch uint8
	}{
		{"black overlays D", x, b.Y + 4, 61},
		{"D below black", x, b.Y + b.Height + 4, 62},
		{"left C4", bounds.X, bounds.Y, 60},
		{"right C5", bounds.X + bounds.Width - 1, bounds.Y, 72},
		{"outside right", bounds.X + bounds.Width, bounds.Y, 0},
	} {
		if got := k.Hit(c.x, c.y); got != c.pitch {
			t.Errorf("%s: got %d want %d", c.label, got, c.pitch)
		}
	}
	if lo, hi := (View{Octave: 0, Octaves: 1}).Range(); lo != 21 || hi != 24 {
		t.Fatalf("lowest range %d..%d", lo, hi)
	}
	if lo, hi := (View{Octave: 7, Octaves: 1}).Range(); lo != 96 || hi != 108 {
		t.Fatalf("highest range %d..%d", lo, hi)
	}
}
