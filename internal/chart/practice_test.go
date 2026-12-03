package chart

import (
	"testing"
	"time"
)

func TestPracticeRealTimeSpeedBoundaries(t *testing.T) {
	song := Song{Notes: []Note{{Pitch: 60, Duration: 100 * time.Millisecond}}}
	for _, tc := range []struct {
		name   string
		speed  float64
		offset time.Duration
		want   Grade
	}{
		{"half-speed-early-perfect", .5, -15 * time.Millisecond, Perfect},
		{"half-speed-early-great", .5, -15*time.Millisecond - 1, Great},
		{"half-speed-late-great", .5, 32500 * time.Microsecond, Great},
		{"half-speed-late-good", .5, 32500*time.Microsecond + 1, Good},
		{"double-speed-perfect", 2, 60 * time.Millisecond, Perfect},
		{"double-speed-good", 2, 200 * time.Millisecond, Good},
		{"double-speed-bad", 2, 200*time.Millisecond + 1, Bad},
		{"double-speed-last-hit", 2, 300 * time.Millisecond, Bad},
		{"double-speed-too-early", 2, -300*time.Millisecond - 1, Wrong},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewPractice(song)
			p.Seek(-time.Second)
			if grade := p.Hit(60, tc.offset, tc.speed); grade != tc.want {
				t.Fatalf("got %v at %v and %gx, want %v", grade, tc.offset, tc.speed, tc.want)
			}
		})
	}
}

func TestPracticeChordsWrongNotesAndMisses(t *testing.T) {
	p := NewPractice(Song{Notes: []Note{
		{Pitch: 60, Duration: 100 * time.Millisecond},
		{Pitch: 64, Duration: 100 * time.Millisecond},
		{Pitch: 67, Duration: 100 * time.Millisecond},
	}})
	if p.Hit(64, 0, 1) != Perfect || p.Hit(61, 0, 1) != Wrong || p.Hit(60, 0, 1) != Perfect {
		t.Fatalf("chord was consumed out of order: %v, %v, %v", p.Result(0), p.Result(1), p.Result(2))
	}
	p.Advance(150*time.Millisecond, 1)
	if p.Result(2) != Pending || p.Stats().Combo != 1 {
		t.Fatalf("target must survive inclusive boundary and wrong note must break combo: grade %v, stats %+v", p.Result(2), p.Stats())
	}
	p.Advance(150*time.Millisecond+1, 1)
	p.Advance(time.Second, 1)
	want := Stats{Score: 200, Hits: 2, Misses: 1, Best: 1, Total: 3}
	if p.Result(2) != Miss || p.Stats() != want {
		t.Fatalf("miss recorded incorrectly: grade %v, stats %+v, want %+v", p.Result(2), p.Stats(), want)
	}
}

func TestPracticeChoosesNearestAndSeekRestarts(t *testing.T) {
	p := NewPractice(Song{Notes: []Note{
		{Pitch: 60, Duration: 100 * time.Millisecond},
		{Pitch: 60, Start: 100 * time.Millisecond, Duration: 100 * time.Millisecond},
	}})
	if grade := p.Hit(60, 50*time.Millisecond, 1); grade != Great || p.Result(0) != Great || p.Result(1) != Pending {
		t.Fatalf("equidistant onset should favor the older note, got %v, %v", p.Result(0), p.Result(1))
	}
	p.Seek(-time.Second)
	if grade := p.Hit(60, 80*time.Millisecond, 1); grade != Perfect || p.Result(0) != Pending || p.Result(1) != Perfect {
		t.Fatalf("closest onset should win after reset, got %v, %v", p.Result(0), p.Result(1))
	}
	p.Seek(100 * time.Millisecond)
	if result := p.Stats(); result != (Stats{Total: 1}) {
		t.Fatalf("seek did not start a fresh, shorter run: %+v", result)
	}
	p.Advance(time.Second, 1)
	if p.Result(0) != Pending || p.Result(1) != Miss || p.Stats().Misses != 1 {
		t.Fatalf("seek should ignore earlier target: grades %v, %v, stats %+v", p.Result(0), p.Result(1), p.Stats())
	}
}

func TestPracticeLongNoteReleaseAndAutomaticCompletion(t *testing.T) {
	p := NewPractice(Song{Notes: []Note{
		{Pitch: 60, Duration: time.Second},
		{Pitch: 64, Duration: time.Second},
		{Pitch: 67, Duration: time.Second},
	}})
	for _, pitch := range []uint8{60, 64, 67} {
		if grade := p.Hit(pitch, 0, 2); grade != Perfect {
			t.Fatalf("onset %d: got %v, want Perfect", pitch, grade)
		}
	}
	p.Release(64, 870*time.Millisecond-1, 2) // just before the scaled tail window
	p.Release(60, 870*time.Millisecond, 2)   // on the inclusive tail boundary
	if got := p.Stats(); got != (Stats{Score: 325, Hits: 3, Best: 3, Total: 3}) {
		t.Fatalf("wrong early/accepted release stats: %+v", got)
	}
	p.Advance(time.Second, 2)     // third pitch was held all the way
	p.Release(67, time.Second, 2) // and cannot earn the hold bonus a second time
	if got := p.Stats(); got != (Stats{Score: 350, Hits: 3, Best: 3, Total: 3}) || p.Result(1) != Perfect {
		t.Fatalf("hold completion must score once without rewriting onsets: %+v, onset %v", got, p.Result(1))
	}
	p.Seek(0)
	p.Hit(60, 0, 1)
	p.Seek(time.Second)
	p.Advance(2*time.Second, 1)
	if got := p.Stats(); got != (Stats{}) {
		t.Fatalf("seek carried a hold bonus into the next run: %+v", got)
	}
}
