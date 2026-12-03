package chart

import (
	"math"
	"sort"
	"time"
)

type Grade uint8

const (
	Pending Grade = iota
	Perfect
	Great
	Good
	Bad
	Miss
	Wrong
)

func (g Grade) String() string {
	names := [...]string{"Pending", "Perfect", "Great", "Good", "Bad", "Miss", "Wrong"}
	if int(g) >= len(names) {
		return "Unknown"
	}
	return names[g]
}

type Stats struct {
	Score, Hits, Misses, Combo, Best, Total int
}

const (
	perfectWindow = 30 * time.Millisecond
	greatWindow   = 65 * time.Millisecond
	goodWindow    = 100 * time.Millisecond
	badWindow     = 150 * time.Millisecond
	longDuration  = 500 * time.Millisecond
	holdBonus     = 25
)

// Practice judges onsets independently and tracks holds for notes of at least
// 500 ms. Positions are chart time; speed is the transport's playback rate.
type Practice struct {
	notes   []Note
	results []Grade
	next    int
	held    []int
	stats   Stats
}

func NewPractice(song Song) *Practice {
	return &Practice{
		notes:   song.Notes,
		results: make([]Grade, len(song.Notes)),
		stats:   Stats{Total: len(song.Notes)},
	}
}

// Seek starts a fresh run containing the notes at or after pos. A negative
// position leaves all notes available, including notes at the very beginning.
func (p *Practice) Seek(pos time.Duration) {
	clear(p.results)
	p.next = sort.Search(len(p.notes), func(i int) bool { return p.notes[i].Start >= pos })
	p.held = p.held[:0]
	p.stats = Stats{Total: len(p.notes) - p.next}
}

func (p *Practice) Result(index int) Grade {
	if index < 0 || index >= len(p.results) {
		return Pending
	}
	return p.results[index]
}

func (p *Practice) Stats() Stats { return p.stats }

// Hit selects the nearest unjudged onset of this pitch, preferring the earlier
// one in a tie. A wrong pitch breaks the combo without consuming an onset.
func (p *Practice) Hit(pitch uint8, pos time.Duration, speed float64) Grade {
	speed = playbackRate(speed)
	p.Advance(pos, speed)
	window := float64(badWindow) * speed
	best, distance := -1, window
	for i := p.next; i < len(p.notes); i++ {
		note := p.notes[i]
		offset := float64(pos) - float64(note.Start)
		if offset < -window {
			break
		}
		if note.Pitch != pitch || p.results[i] != Pending {
			continue
		}
		if delta := math.Abs(offset); delta <= window && (best < 0 || delta < distance) {
			best, distance = i, delta
		}
	}
	if best < 0 {
		p.stats.Combo = 0
		return Wrong
	}

	var grade Grade
	var score int
	switch {
	case distance <= float64(perfectWindow)*speed:
		grade, score = Perfect, 100
	case distance <= float64(greatWindow)*speed:
		grade, score = Great, 80
	case distance <= float64(goodWindow)*speed:
		grade, score = Good, 60
	default:
		grade, score = Bad, 40
	}
	p.results[best] = grade
	p.stats.Score += score
	p.stats.Hits++
	p.stats.Combo++
	p.stats.Best = max(p.stats.Best, p.stats.Combo)
	if p.notes[best].Duration >= longDuration {
		p.held = append(p.held, best)
	}
	return grade
}

// Advance expires unplayed onsets strictly after their late window and awards
// the hold bonus for keys still down at the end of their long notes.
func (p *Practice) Advance(pos time.Duration, speed float64) {
	window := float64(badWindow) * playbackRate(speed)
	for p.next < len(p.notes) {
		if p.results[p.next] == Pending {
			if float64(pos)-float64(p.notes[p.next].Start) <= window {
				break
			}
			p.results[p.next] = Miss
			p.stats.Misses++
			p.stats.Combo = 0
		}
		p.next++
	}

	held := p.held[:0]
	for _, index := range p.held {
		note := p.notes[index]
		if pos >= note.Start+note.Duration {
			p.stats.Score += holdBonus
		} else {
			held = append(held, index)
		}
	}
	p.held = held
}

// Release judges active holds of this pitch. Releasing within 65 ms real time
// of the tail earns the hold bonus; an earlier release breaks combo. Neither
// outcome changes the onset grade or counts as a second hit or miss.
func (p *Practice) Release(pitch uint8, pos time.Duration, speed float64) {
	speed = playbackRate(speed)
	p.Advance(pos, speed)
	held := p.held[:0]
	for _, index := range p.held {
		note := p.notes[index]
		if note.Pitch != pitch {
			held = append(held, index)
			continue
		}
		if float64(note.Start+note.Duration)-float64(pos) <= float64(greatWindow)*speed {
			p.stats.Score += holdBonus
		} else {
			p.stats.Combo = 0
		}
	}
	p.held = held
}

func playbackRate(speed float64) float64 {
	if speed <= 0 || math.IsNaN(speed) || math.IsInf(speed, 0) {
		return 1
	}
	return speed
}
