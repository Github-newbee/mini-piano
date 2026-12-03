package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"mini-piano/internal/chart"
	"mini-piano/internal/piano"
)

func TestVivaKeyReleaseKeepsPitchAcrossShiftAndOctave(t *testing.T) {
	s := &session{settings: saved{Width: 920, Height: 356, View: piano.View{Octave: 4}}, keyboard: make(map[string]uint8), pointers: make(map[int32]uint8)}
	s.setSong("", chart.Demo())
	d, err := app.NewDriver(s.config(), nil)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(err)
	t.Cleanup(d.Close)
	check(d.Click(460, 230))
	check(d.KeyDown(gfx.KeyUnknown, " "))
	if !s.spacePedal {
		t.Fatal("printable space did not engage the pedal")
	}
	check(d.KeyUp(gfx.KeyUnknown, " "))
	if s.spacePedal {
		t.Fatal("printable space left the pedal down")
	}
	check(d.KeyDown(gfx.KeyShiftLeft, ""))
	check(d.KeyDown(gfx.KeyUnknown, "Z"))
	check(d.KeyDown(gfx.KeyUnknown, "Z"))
	if s.held[44] != 1 {
		t.Fatalf("shifted Z sounded %d times at F4", s.held[44])
	}
	check(d.KeyUp(gfx.KeyShiftLeft, ""))
	check(d.KeyUp(gfx.KeyUnknown, "z"))
	if s.held[44] != 0 {
		t.Fatal("shifted Z stayed down after Shift was released")
	}

	check(d.Click(65, 76))
	check(d.KeyDown(gfx.KeyUnknown, "A"))
	check(d.KeyDown(gfx.KeyUnknown, "D"))
	check(d.KeyDown(gfx.KeySpace, ""))
	check(d.KeyDown(gfx.KeyRight, ""))
	if s.held[60-piano.Low] != 1 || s.held[64-piano.Low] != 1 || !s.spacePedal || s.settings.View.Octave != 5 {
		t.Fatalf("chord or pedal not held after moving up an octave: %v / %v", s.keyboard, s.spacePedal)
	}
	check(d.KeyUp(gfx.KeyUnknown, "A"))
	if s.held[60-piano.Low] != 0 || s.held[64-piano.Low] != 1 {
		t.Fatal("octave change caused the wrong note-off")
	}
	check(d.DeactivateWindow())
	if s.held != [piano.Count]int{} || s.spacePedal {
		t.Fatal("window deactivation left a key or pedal down")
	}
}

func TestPracticeFinishesAfterLastNoteJudgmentWindow(t *testing.T) {
	s := &session{mode: practice, settings: saved{Speed: 2}}
	s.setSong("", chart.Song{Notes: []chart.Note{{Pitch: 60, Velocity: 80, Duration: 20 * time.Millisecond}}, End: 20 * time.Millisecond})
	t0 := time.Now()
	s.start(t0)
	s.advance(t0.Add(leadIn + 149*time.Millisecond))
	if s.finished || s.game.Stats().Misses != 0 {
		t.Fatal("short final note ended before late hits could be judged")
	}
	s.advance(t0.Add(leadIn + 151*time.Millisecond))
	if !s.finished || s.game.Stats().Misses != 1 {
		t.Fatal("expired final note was not counted before ending")
	}
}

func TestPracticeHoldAcrossPause(t *testing.T) {
	for _, tc := range []struct {
		action string
		score  int
	}{{"release", 100}, {"deactivate", 100}, {"keep holding", 125}} {
		t.Run(tc.action, func(t *testing.T) {
			s := &session{mode: practice, settings: saved{Speed: 2}}
			s.setSong("", chart.Song{Notes: []chart.Note{{Pitch: 60, Duration: time.Second}}, End: time.Second})
			now := time.Now()
			s.start(now.Add(-leadIn))
			s.strike(60, now)
			s.pause(now.Add(100 * time.Millisecond))
			switch tc.action {
			case "release":
				s.lift(60, now.Add(2*time.Second))
			case "deactivate":
				s.inactive()
			}
			s.start(now.Add(3 * time.Second))
			s.advance(now.Add(4 * time.Second))
			if got := s.game.Stats().Score; got != tc.score {
				t.Fatalf("score = %d, want %d", got, tc.score)
			}
		})
	}
}

func TestBrowseAndRemoveMissingLibraryEntry(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.mid")
	next := filepath.Join(dir, "song.json")
	if err := os.WriteFile(next, []byte(`{"version":1,"title":"Next","notes":[{"time":0,"duration":1,"midi":60}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	s := &session{mode: listen, settings: saved{Width: 920, Height: 356, Paths: []string{missing, next}, Speed: 2}}
	s.setSong("", chart.Demo())
	d, err := app.NewDriver(s.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	if err := d.Move(100, 76); err != nil {
		t.Fatal(err)
	}
	click := func(x float32) {
		t.Helper()
		if err := d.Click(x, 76); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for s.loading {
			if time.Now().After(deadline) {
				t.Fatal("timed out loading library entry")
			}
			if err := d.Pump(); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Millisecond)
		}
	}
	click(100)
	if s.song.Title != "夜间巡航" || s.song.End != 20*time.Second || len(s.song.Notes) != 184 {
		t.Fatal("next from Twinkle did not load the eight-bar duet")
	}
	selected := s.settings.Selected
	click(100) // Next from the second built-in encounters the missing file.
	if s.libraryIndex() != len(builtins) || s.settings.Selected != selected {
		t.Fatal("failed selection replaced the built-in or left the library cursor behind")
	}
	click(100)
	if s.settings.Selected != next || s.song.Title != "Next" {
		t.Fatal("could not navigate past the missing entry")
	}
	click(710) // Play the valid entry, then browse back to the missing one.
	click(42)
	click(158) // Remove the failed entry while playback continues.
	if !slices.Equal(s.settings.Paths, []string{next}) || s.libraryIndex() != len(builtins) ||
		s.settings.Selected != next || s.song.Title != "Next" || !s.playing {
		t.Fatal("removing the failed entry did not preserve the active song and playback")
	}
}

func TestSeekAndSpeedPreserveTransportPosition(t *testing.T) {
	s := &session{mode: listen, settings: saved{Speed: 2}}
	s.setSong("", chart.Demo())
	t0 := time.Now()
	s.start(t0)
	s.changeSpeed(t0.Add(time.Second))
	if got := s.timeAt(t0.Add(2 * time.Second)); got != 2250*time.Millisecond {
		t.Fatalf("speed change jumped to %s", got)
	}
	s.seek(3*time.Second, t0.Add(2*time.Second))
	if got := s.timeAt(t0.Add(3 * time.Second)); got != 4250*time.Millisecond {
		t.Fatalf("seek jumped to %s", got)
	}
	s.pause(t0.Add(3 * time.Second))
	if got := s.timeAt(t0.Add(5 * time.Second)); got != 4250*time.Millisecond {
		t.Fatalf("paused position drifted to %s", got)
	}
}

func TestPlaybackControlsStartPauseChangeSpeedAndSeek(t *testing.T) {
	s := &session{mode: listen, settings: saved{Width: 920, Height: 356, Speed: 2}}
	s.setSong("", chart.Demo())
	d, err := app.NewDriver(s.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	click := func(x, y float32) {
		t.Helper()
		if err := d.Click(x, y); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Move(710, 76); err != nil {
		t.Fatal(err)
	}
	click(710, 76)
	if !s.playing {
		t.Fatal("play did not start the transport")
	}
	click(863, 76)
	if !s.playing || s.speed() != 1.25 {
		t.Fatal("changing speed interrupted playback or selected the wrong rate")
	}
	click(710, 76)
	if s.playing {
		t.Fatal("play did not pause an active transport")
	}
	click(410, 109)
	if s.playing || s.position != s.song.End/2 {
		t.Fatalf("seeking while paused should leave the transport halfway and paused; got %v / %v", s.position, s.playing)
	}
}

func TestFloatingChromeFollowsPointerWithoutMovingTheKeys(t *testing.T) {
	s := &session{settings: saved{Width: 920, Height: 356}}
	s.setSong("", chart.Demo())
	d, err := app.NewDriver(s.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wantHit := func(x, y float32, want gfx.ID) {
		t.Helper()
		if got, _ := d.HitTest(x, y); got != want {
			t.Fatalf("hit at (%g,%g): got %v, want %v", x, y, got, want)
		}
	}
	wantHit(888, 28, gfx.ID{})
	wantHit(400, 220, gfx.Item(keybed))
	check(d.Move(400, 220))
	wantHit(888, 28, gfx.Item(closeButton))
	wantHit(400, 220, gfx.Item(keybed))
	check(d.Move(888, 28))
	wantHit(888, 28, gfx.Item(closeButton))
	check(d.Leave())
	wantHit(888, 28, gfx.ID{})
	wantHit(400, 220, gfx.Item(keybed))

	check(d.Key(gfx.KeyTab, 0))
	wantHit(58, 28, gfx.Item(freeButton))
	wantHit(888, 28, gfx.ID{})
	check(d.Key(gfx.KeyEscape, 0))
	wantHit(58, 28, gfx.ID{})
}

func TestMiddleDragDoesNotPlayOrEndOnAnotherButton(t *testing.T) {
	original := beginNativeMove
	t.Cleanup(func() { beginNativeMove = original })
	steps := 0
	beginNativeMove = func(gfx.PointerEvent) func(gfx.PointerEvent) {
		return func(gfx.PointerEvent) { steps++ }
	}
	s := &session{settings: saved{Width: 920, Height: 356}, pointers: make(map[int32]uint8)}
	s.setSong("", chart.Demo())
	d, err := app.NewDriver(s.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(d.Move(400, 240))
	check(d.Press(400, 240, gfx.PointerButtonMiddle))
	check(d.Move(430, 260))
	before := steps
	check(d.Press(430, 260, gfx.PointerButtonPrimary))
	check(d.Release(430, 260, gfx.PointerButtonPrimary))
	check(d.Move(450, 280))
	if before == 0 || steps <= before || s.held != [piano.Count]int{} {
		t.Fatal("middle drag stopped on a left-click or struck a note")
	}
	check(d.Release(450, 280, gfx.PointerButtonMiddle))
	before = steps
	check(d.Move(470, 300))
	if steps != before {
		t.Fatal("window kept dragging after the middle button was released")
	}
	check(d.Press(470, 300, gfx.PointerButtonPrimary))
	if s.held == [piano.Count]int{} {
		t.Fatal("left-click could not play after dragging")
	}
	check(d.Release(470, 300, gfx.PointerButtonPrimary))
}
