package piano

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
)

const (
	Low           = 21
	High          = 108
	Count         = High - Low + 1
	fullBindings  = "ZXCVBNM,./ASDFGHJKL;'QWERTYUIOP[1234567890-="
	localBindings = "AWSEDFTGYHUJK"
)

var (
	names     = [12]string{"C", "C♯", "D", "D♯", "E", "F", "F♯", "G", "G♯", "A", "A♯", "B"}
	black     = [12]bool{1: true, 3: true, 6: true, 8: true, 10: true}
	noteNames = func() (labels [Count]string) {
		for i := range labels {
			n := i + Low
			labels[i] = names[n%12] + strconv.Itoa(n/12-1)
		}
		return
	}()
)

// View uses zero Octaves for the entire A0–C8 range.
type View struct{ Octave, Octaves int }

func (v View) Range() (int, int) {
	if v.Octaves == 0 {
		return Low, High
	}
	base := 12 * (v.Octave + 1)
	return max(Low, base), min(High, base+12*v.Octaves)
}

func (v View) Pitch(key string, shift bool) (uint8, bool) {
	key = strings.ToUpper(key)
	if len(key) != 1 {
		return 0, false
	}
	bindings, base := fullBindings, Low
	if v.Octaves > 0 {
		bindings, base = localBindings, 12*(v.Octave+1)
	} else if shift {
		base += len(fullBindings)
	}
	i := strings.IndexByte(bindings, key[0])
	n := base + i
	return uint8(n), i >= 0 && n >= Low && n <= High
}

func Name(pitch uint8) string { return noteNames[pitch-Low] }

func (v View) Shortcut(pitch uint8) (label string, shift bool) {
	if v.Octaves > 0 {
		i := int(pitch) - 12*(v.Octave+1)
		if i >= 0 && i < len(localBindings) {
			return localBindings[i : i+1], false
		}
		return "", false
	}
	i := int(pitch) - Low
	return fullBindings[i%len(fullBindings) : i%len(fullBindings)+1], i >= len(fullBindings)
}

type Key struct {
	Rect  gfx.Rect
	Pitch uint8
	Black bool
}

type Keyboard struct {
	Keys      [Count]Key // indexed by pitch - Low
	Low, High int
}

func Layout(bounds gfx.Rect, v View) Keyboard {
	lo, hi := v.Range()
	k := Keyboard{Low: lo, High: hi}
	whites := 0
	for n := lo; n <= hi; n++ {
		if !black[n%12] {
			whites++
		}
	}
	w := bounds.Width / float32(whites)
	x := bounds.X
	for n := lo; n <= hi; n++ {
		key := Key{Rect: gfx.Rect{X: x, Y: bounds.Y, Width: w, Height: bounds.Height}, Pitch: uint8(n), Black: black[n%12]}
		if key.Black {
			key.Rect.X -= .30 * w
			key.Rect.Width *= .60
			key.Rect.Height *= .62
		} else {
			x += w
		}
		k.Keys[n-Low] = key
	}
	return k
}

func (k *Keyboard) Hit(x, y float32) uint8 {
	var white uint8
	for n := k.Low; n <= k.High; n++ {
		key := k.Keys[n-Low]
		r := key.Rect
		if x >= r.X && x < r.X+r.Width && y >= r.Y && y < r.Y+r.Height {
			if key.Black {
				return key.Pitch
			}
			white = key.Pitch
		}
	}
	return white
}
