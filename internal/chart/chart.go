// Package chart imports piano charts and judges practice input against them.
package chart

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

type Hand uint8

const (
	Right Hand = iota
	Left
)

const (
	lowestPitch  = 21
	highestPitch = 108
)

type Note struct {
	Pitch, Velocity uint8
	Start, Duration time.Duration
	Hand            Hand
}

// Song.Notes is ordered by onset and must be treated as read-only. End is the
// latest note end, not the end-of-track time or the last note's onset.
type Song struct {
	Title string
	Notes []Note
	End   time.Duration
}

//go:embed twinkle.json
var demoJSON []byte

//go:embed night-cruise.json
var nightCruiseJSON []byte

func mustReadJSON(data []byte) Song {
	song, err := readJSON(data)
	if err != nil {
		panic(err)
	}
	return song
}

var demo = mustReadJSON(demoJSON)
var nightCruise = mustReadJSON(nightCruiseJSON)

// Demo returns the built-in Twinkle chart, independent of earlier calls.
func Demo() Song {
	song := demo
	song.Notes = slices.Clone(song.Notes)
	return song
}

func NightCruise() Song {
	song := nightCruise
	song.Notes = slices.Clone(song.Notes)
	return song
}

// ReadFile imports a browser version-1 JSON chart or an SMF 0/1 PPQN MIDI file.
func ReadFile(path string) (Song, error) {
	var song Song
	var err error
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json":
		var data []byte
		data, err = os.ReadFile(path)
		if err == nil {
			song, err = readJSON(data)
		}
	case ".mid", ".midi":
		song, err = readMIDI(path)
	default:
		err = fmt.Errorf("expected a .json, .mid, or .midi file")
	}
	if err != nil {
		return Song{}, fmt.Errorf("read chart %q: %w", path, err)
	}
	return song, nil
}

func readJSON(data []byte) (Song, error) {
	var raw struct {
		Version float64 `json:"version"`
		Title   string  `json:"title"`
		Notes   []struct {
			Time     *float64 `json:"time"`
			MIDI     float64  `json:"midi"`
			Duration float64  `json:"duration"`
		} `json:"notes"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Song{}, err
	}
	song := Song{Title: strings.TrimSpace(raw.Title)}
	if raw.Version != 1 || song.Title == "" || len(raw.Notes) == 0 {
		return Song{}, fmt.Errorf("expected a version-1 chart with a title and notes")
	}
	song.Notes = make([]Note, 0, len(raw.Notes))
	for i, n := range raw.Notes {
		if n.Time == nil || n.MIDI < lowestPitch || n.MIDI > highestPitch || math.Trunc(n.MIDI) != n.MIDI {
			return Song{}, fmt.Errorf("note %d: expected a piano MIDI pitch, start, and positive duration", i+1)
		}
		start, okStart := seconds(*n.Time)
		duration, okDuration := seconds(n.Duration)
		if !okStart || !okDuration || duration == 0 || start > math.MaxInt64-duration {
			return Song{}, fmt.Errorf("note %d: timing is negative, zero-length, or out of range", i+1)
		}
		song.add(uint8(n.MIDI), 80, start, duration)
	}
	song.order()
	return song, nil
}

func seconds(n float64) (time.Duration, bool) {
	ns := math.Round(n * float64(time.Second))
	if n < 0 || ns >= 1<<63 {
		return 0, false
	}
	return time.Duration(ns), true
}

func (s *Song) add(pitch, velocity uint8, start, duration time.Duration) {
	// A chart need not name its hands. Split at middle C consistently for both
	// formats: pitches below C4 are assigned left, C4 and above right.
	hand := Right
	if pitch < 60 {
		hand = Left
	}
	s.Notes = append(s.Notes, Note{Pitch: pitch, Velocity: velocity, Start: start, Duration: duration, Hand: hand})
	s.End = max(s.End, start+duration)
}

func (s *Song) order() {
	sort.SliceStable(s.Notes, func(i, j int) bool { return s.Notes[i].Start < s.Notes[j].Start })
}
