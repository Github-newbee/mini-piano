package desktop

import (
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"mini-piano/internal/piano"
)

const (
	keybed = 1 + iota
	freeButton
	listenButton
	practiceButton
	importButton
	topButton
	volumeSlider
	rangeButton
	octaveDown
	octaveUp
	toneButton
	pedalButton
	labelsButton
	playButton
	resetButton
	speedButton
	previousButton
	nextButton
	seekSlider
	removeButton
	closeButton
	moveHandle
	resizeHandle
)

var handled = gfx.EventResult{Handled: true, Repaint: true}
var playFocus = gfx.EventResult{Handled: true, Repaint: true, Focus: gfx.Item(keybed)}

func (s *session) config() app.Config {
	return app.Config{
		Title: "迷你钢琴 · Mini Piano", Width: s.settings.Width, Height: s.settings.Height,
		MinWidth: minWidth, MinHeight: minHeight, Origin: s.settings.Origin,
		WindowMode: app.WindowFrameless, Transparent: true,
		Paint: s.paint, OnPointer: s.pointer, OnKey: s.key, Invalidator: &s.wake,
		OnWake: func() { s.advance(time.Now()) },
		OnDeactivate: func() gfx.EventResult {
			s.pointerInside, s.keyboardTools = false, false
			s.inactive()
			return handled
		},
		OnMinimize: func(minimized bool) {
			if minimized {
				s.inactive()
			}
		},
		OnFrameChange: func(r gfx.Rect) {
			s.settings.Width, s.settings.Height = int(r.Width), int(r.Height)
			if s.settings.Origin == nil {
				s.settings.Origin = new(gfx.Point)
			}
			*s.settings.Origin = gfx.Point{X: r.X, Y: r.Y}
		},
		OnFileDrop: func(e gfx.FileDropEvent) gfx.EventResult {
			if e.Phase == gfx.FileDropDrop && len(e.Paths) > 0 {
				s.openSong(e.Paths[0], true)
			}
			return handled
		},
		OnScroll: func(e gfx.ScrollEvent) gfx.EventResult {
			if e.Target != gfx.Item(keybed) || s.view().Octaves == 0 {
				return gfx.EventResult{}
			}
			delta := e.DeltaX
			if delta == 0 {
				delta = e.DeltaY
			}
			if delta != 0 {
				direction := 1
				if delta < 0 {
					direction = -1
				}
				s.moveOctave(direction)
			}
			return handled
		},
		TextInput: func(c app.TextInputContext) *app.TextInput {
			if c.ID != gfx.Item(keybed) {
				return nil
			}
			return &app.TextInput{Bounds: rect(0, 0, 1, 1), FontSize: 12, KeyReleases: true, DisableIME: true, HideNativeOverlays: true,
				OnEvent: func(app.TextEvent) (app.TextState, error) { return app.TextState{}, nil },
			}
		},
	}
}

func (s *session) key(e gfx.KeyEvent) gfx.EventResult {
	// Windows delivers a plain space to a Viva terminal as a printable key.
	if e.Key == gfx.KeyUnknown && e.Text == " " {
		e.Key = gfx.KeySpace
	}
	id := strings.ToUpper(e.Text)
	now := time.Now()
	if e.Release {
		if e.Key == gfx.KeySpace && s.spacePedal {
			s.spacePedal = false
			s.pedal()
			return handled
		}
		if pitch, ok := s.keyboard[id]; ok {
			delete(s.keyboard, id)
			s.lift(pitch, now)
			return handled
		}
		return gfx.EventResult{}
	}
	if e.Key == gfx.KeyTab && !s.pointerInside && !s.keyboardTools {
		s.keyboardTools = true
		return gfx.EventResult{Repaint: true, ContinueTraversal: true}
	}
	if e.Key == gfx.KeyEscape && s.keyboardTools {
		s.keyboardTools = false
		s.inactive()
		return playFocus
	}
	for _, slider := range []int{volumeSlider, seekSlider} {
		if e.Target != gfx.Item(slider) || (e.Key != gfx.KeyLeft && e.Key != gfx.KeyRight) {
			continue
		}
		step := 1
		if e.Key == gfx.KeyLeft {
			step = -1
		}
		if slider == volumeSlider {
			s.setVolume(s.settings.Volume + float32(step)*.05)
		} else {
			s.seek(clampTime(s.timeAt(now)+time.Duration(step)*time.Second, s.song.End), now)
		}
		return handled
	}
	if e.Target != gfx.Item(keybed) || e.Modifiers&(gfx.ModifierControl|gfx.ModifierAlt|gfx.ModifierMeta) != 0 {
		return gfx.EventResult{}
	}
	switch e.Key {
	case gfx.KeySpace:
		if !e.Repeat {
			s.spacePedal = true
			s.pedal()
		}
		return handled
	case gfx.KeyLeft, gfx.KeyRight:
		if s.view().Octaves != 0 {
			if e.Key == gfx.KeyLeft {
				s.moveOctave(-1)
			} else {
				s.moveOctave(1)
			}
			return handled
		}
	case gfx.KeyEscape:
		s.inactive()
		return handled
	}
	pitch, ok := s.view().Pitch(id, e.Modifiers&gfx.ModifierShift != 0)
	if !ok {
		return gfx.EventResult{}
	}
	if !e.Repeat && s.keyboard[id] == 0 {
		s.keyboard[id] = pitch
		s.strike(pitch, now)
	}
	return handled
}

func (s *session) pointer(e gfx.PointerEvent) gfx.EventResult {
	inside := e.Kind != gfx.PointerExit && e.X >= 0 && e.Y >= 0 && e.X < e.Viewport.Width && e.Y < e.Viewport.Height
	repaint := inside != s.pointerInside
	s.pointerInside = inside
	if inside && (e.Kind == gfx.PointerMove || e.Kind == gfx.PointerDown) && s.keyboardTools {
		s.keyboardTools = false
		repaint = true
	}
	if s.dragControl == gfx.Item(moveHandle) && e.PointerID == s.dragPointer {
		switch {
		case e.Kind == gfx.PointerMove:
			s.moveStep(e)
		case e.Kind == gfx.PointerUp && e.Button == s.moveButton:
			s.moveStep(e)
			s.dragControl, s.moveStep = gfx.ID{}, nil
		}
		return handled
	}
	middle := e.Button == gfx.PointerButtonMiddle
	movePress := e.Kind == gfx.PointerDown && e.Button == gfx.PointerButtonPrimary && e.Target == gfx.Item(moveHandle)
	if middle || movePress {
		_, playing := s.pointers[e.PointerID]
		if e.Kind == gfx.PointerDown && inside && !playing && s.dragControl.IsZero() && beginNativeMove != nil {
			if step := beginNativeMove(e); step != nil {
				s.dragControl, s.dragPointer = gfx.Item(moveHandle), e.PointerID
				s.moveButton, s.moveStep = e.Button, step
				return handled
			}
		}
		return gfx.EventResult{Handled: true, Repaint: repaint}
	}
	now := time.Now()
	if e.Kind == gfx.PointerDown && e.Button == gfx.PointerButtonPrimary {
		if e.Target == gfx.Item(resizeHandle) && s.window != nil && s.dragControl.IsZero() {
			s.dragControl, s.dragPointer = e.Target, e.PointerID
			s.resizeFrom = rect(e.ScreenX, e.ScreenY, e.Viewport.Width, e.Viewport.Height)
			return handled
		}
		if e.Target == gfx.Item(volumeSlider) || e.Target == gfx.Item(seekSlider) {
			if !s.dragControl.IsZero() {
				return handled
			}
			s.dragControl, s.dragPointer = e.Target, e.PointerID
			if e.Target == gfx.Item(seekSlider) {
				s.scrubResume = s.playing
				if s.playing {
					s.pause(now)
				}
			}
			s.drag(e.X, e.Viewport)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: e.Target}
		}
		if e.Target == gfx.Item(keybed) {
			s.pointers[e.PointerID] = 0
			s.slideKey(e, now)
			return playFocus
		}
	}
	if !s.dragControl.IsZero() && e.PointerID == s.dragPointer {
		if s.dragControl == gfx.Item(resizeHandle) && (e.Kind == gfx.PointerMove || e.Kind == gfx.PointerUp) {
			s.resizeWindow(e)
			if e.Kind == gfx.PointerUp {
				s.dragControl = gfx.ID{}
			}
			return handled
		}
		switch e.Kind {
		case gfx.PointerMove:
			s.drag(e.X, e.Viewport)
			return handled
		case gfx.PointerUp:
			s.drag(e.X, e.Viewport)
			seeking := s.dragControl == gfx.Item(seekSlider)
			s.dragControl = gfx.ID{}
			if seeking {
				s.seek(s.scrubPosition, now)
				if s.scrubResume && s.scrubPosition < s.song.End {
					s.start(now)
				}
				return playFocus
			}
			return handled
		}
	}
	if pitch, ok := s.pointers[e.PointerID]; ok {
		switch e.Kind {
		case gfx.PointerMove:
			s.slideKey(e, now)
			return handled
		case gfx.PointerExit:
			if pitch != 0 {
				s.lift(pitch, now)
				s.pointers[e.PointerID] = 0
			}
			return handled
		case gfx.PointerUp:
			if pitch != 0 {
				s.lift(pitch, now)
			}
			delete(s.pointers, e.PointerID)
			return handled
		}
	}
	return gfx.EventResult{Repaint: repaint}
}

// beginNativeMove is available on Windows and returns the step for one drag.
var beginNativeMove func(gfx.PointerEvent) func(gfx.PointerEvent)

func (s *session) resizeWindow(e gfx.PointerEvent) {
	w := min(65535, max(minWidth, int(s.resizeFrom.Width+e.ScreenX-s.resizeFrom.X)))
	h := min(65535, max(minHeight, int(s.resizeFrom.Height+e.ScreenY-s.resizeFrom.Y)))
	if w == int(e.Viewport.Width) && h == int(e.Viewport.Height) {
		return
	}
	if err := s.window.SetSize(w, h); err != nil {
		s.status = "无法调整窗口大小：" + err.Error()
		s.dragControl = gfx.ID{}
	}
}

func (s *session) slideKey(e gfx.PointerEvent, now time.Time) {
	keyboard := piano.Layout(geometry(e.Viewport, s.mode).keys, s.view())
	pitch := keyboard.Hit(e.X, e.Y)
	old := s.pointers[e.PointerID]
	if pitch == old {
		return
	}
	if old != 0 {
		s.lift(old, now)
	}
	s.pointers[e.PointerID] = pitch
	if pitch != 0 {
		s.strike(pitch, now)
	}
}

func (s *session) drag(x float32, size gfx.Size) {
	g := geometry(size, s.mode)
	if s.dragControl == gfx.Item(volumeSlider) {
		s.setVolume(fraction(x, sliderTrack(volumeControl(g.volume))))
		return
	}
	s.scrubPosition = time.Duration(float64(s.song.End) * float64(fraction(x, sliderTrack(g.progress))))
}

func (s *session) strike(pitch uint8, now time.Time) {
	i := pitch - piano.Low
	s.held[i]++
	if s.held[i] != 1 {
		return
	}
	if s.sound != nil {
		s.sound.NoteOn(pitch, 100)
	}
	if s.mode == practice && s.playing {
		s.advance(now)
		if s.playing {
			s.grade = s.game.Hit(pitch, s.timeAt(now), s.speed())
		}
	}
}

func (s *session) lift(pitch uint8, now time.Time) {
	i := pitch - piano.Low
	s.held[i]--
	if s.held[i] != 0 {
		return
	}
	if s.sound != nil {
		s.sound.NoteOff(pitch)
	}
	if s.mode == practice {
		s.game.Release(pitch, s.timeAt(now), s.speed())
	}
}

func (s *session) inactive() {
	now := time.Now()
	if s.mode == practice {
		for i, count := range s.held {
			if count > 0 {
				s.game.Release(uint8(i+piano.Low), s.timeAt(now), s.speed())
			}
		}
		s.pause(now)
	}
	clear(s.keyboard)
	clear(s.pointers)
	clear(s.held[:])
	s.dragControl = gfx.ID{}
	s.moveStep = nil
	s.spacePedal, s.latchPedal = false, false
	if s.sound != nil {
		s.sound.AllOff()
	}
}

func (s *session) pedal() {
	if s.sound != nil {
		s.sound.Sustain(s.spacePedal || s.latchPedal)
	}
}

func (s *session) moveOctave(delta int) {
	v := &s.settings.View
	v.Octave = min(max(v.Octave+delta, 0), 8-max(1, v.Octaves))
}

func (s *session) setVolume(v float32) {
	s.settings.Volume = min(max(v, 0), 1)
	if s.sound != nil {
		s.sound.SetVolume(s.settings.Volume)
	}
}

func clampTime(pos, end time.Duration) time.Duration { return min(max(pos, 0), end) }
