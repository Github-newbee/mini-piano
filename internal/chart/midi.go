package chart

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gitlab.com/gomidi/midi/v2/smf"
)

func readMIDI(path string) (Song, error) {
	file, err := os.Open(path)
	if err != nil {
		return Song{}, err
	}
	defer file.Close()

	// Validate the division before calling gomidi: its tempo calculation
	// assumes metric ticks even when the file declares SMPTE timing.
	reader := bufio.NewReader(file)
	header, err := reader.Peek(14)
	if err != nil || string(header[:4]) != "MThd" {
		return Song{}, fmt.Errorf("invalid MIDI header")
	}
	format := binary.BigEndian.Uint16(header[8:10])
	tracks := binary.BigEndian.Uint16(header[10:12])
	ppqn := uint64(binary.BigEndian.Uint16(header[12:14]))
	if format > 1 {
		return Song{}, fmt.Errorf("only MIDI formats 0 and 1 are supported")
	}
	if tracks == 0 || (format == 0 && tracks != 1) {
		return Song{}, fmt.Errorf("invalid MIDI track count")
	}
	if ppqn == 0 || ppqn >= 0x8000 {
		return Song{}, fmt.Errorf("MIDI must use PPQN timing")
	}
	midi, err := smf.ReadFrom(reader)
	if err != nil {
		return Song{}, err
	}

	var title string
	var notes []midiNote
	var changes []midiTempo
	for trackIndex, track := range midi.Tracks {
		if !track.IsClosed() {
			return Song{}, fmt.Errorf("MIDI track %d has no end-of-track event", trackIndex+1)
		}
		var tick uint64
		// Keep the oldest unmatched Note On first, independently for each
		// track/channel/key. One release closes one onset, even on overlaps.
		pending := make(map[uint16][]int)
		for _, event := range track {
			tick += uint64(event.Delta)
			msg := event.Message
			var channel, pitch, velocity uint8
			if msg.GetNoteOn(&channel, &pitch, &velocity) || msg.GetNoteOff(&channel, &pitch, nil) {
				if channel == 9 || pitch < lowestPitch || pitch > highestPitch {
					continue
				}
				key := uint16(channel)<<8 | uint16(pitch)
				if velocity != 0 {
					pending[key] = append(pending[key], len(notes))
					notes = append(notes, midiNote{start: tick, pitch: pitch, velocity: velocity})
				} else if queue := pending[key]; len(queue) != 0 {
					notes[queue[0]].end = tick
					if len(queue) == 1 {
						pending[key] = queue[:0]
					} else {
						pending[key] = queue[1:]
					}
				}
			} else if msg.Is(smf.MetaTempoMsg) {
				var bpm float64
				if !msg.GetMetaTempo(&bpm) || bpm <= 0 || math.IsInf(bpm, 0) {
					return Song{}, fmt.Errorf("invalid MIDI tempo at tick %d", tick)
				}
				// Tempo is encoded as whole microseconds per quarter note.
				nsPerQuarter := uint64(math.Round(60_000_000/bpm)) * 1000
				changes = append(changes, midiTempo{tick: tick, nsPerQuarter: nsPerQuarter})
			} else if trackIndex == 0 && title == "" {
				msg.GetMetaTrackName(&title)
				title = strings.TrimSpace(title)
			}
		}
	}
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}

	tempos, err := midiTempos(changes, ppqn)
	if err != nil {
		return Song{}, err
	}
	song := Song{Title: title, Notes: make([]Note, 0, len(notes))}
	for _, n := range notes {
		if n.end <= n.start { // Ignore unmatched and zero-length notes.
			continue
		}
		start, err := midiTimeAt(tempos, n.start, ppqn)
		if err != nil {
			return Song{}, err
		}
		end, err := midiTimeAt(tempos, n.end, ppqn)
		if err != nil {
			return Song{}, err
		}
		if end > start {
			song.add(n.pitch, n.velocity, start, end-start)
		}
	}
	if len(song.Notes) == 0 {
		return Song{}, fmt.Errorf("MIDI contains no playable piano notes")
	}
	song.order()
	return song, nil
}

type midiNote struct {
	start, end      uint64
	pitch, velocity uint8
}

type midiTempo struct {
	tick, nsPerQuarter uint64
	elapsed            time.Duration
	remainder          uint64
}

func midiTempos(changes []midiTempo, ppqn uint64) ([]midiTempo, error) {
	// At a shared tick the last event in file order wins. A stable sort
	// retains that order even when tempo events are in different tracks.
	sort.SliceStable(changes, func(i, j int) bool { return changes[i].tick < changes[j].tick })
	tempos := make([]midiTempo, 1, len(changes)+1)
	tempos[0].nsPerQuarter = 500_000_000 // SMF default: 120 BPM.
	for _, change := range changes {
		last := tempos[len(tempos)-1]
		elapsed, remainder, err := last.timeAt(change.tick, ppqn)
		if err != nil {
			return nil, err
		}
		change.elapsed, change.remainder = elapsed, remainder
		if last.tick == change.tick {
			tempos[len(tempos)-1] = change
		} else {
			tempos = append(tempos, change)
		}
	}
	return tempos, nil
}

func midiTimeAt(tempos []midiTempo, tick, ppqn uint64) (time.Duration, error) {
	i := sort.Search(len(tempos), func(i int) bool { return tempos[i].tick > tick }) - 1
	elapsed, _, err := tempos[i].timeAt(tick, ppqn)
	return elapsed, err
}

func (tempo midiTempo) timeAt(tick, ppqn uint64) (time.Duration, uint64, error) {
	// Carry the fractional nanosecond across tempo changes. Wide arithmetic
	// keeps intermediate tick products exact even for very long tracks.
	hi, lo := bits.Mul64(tick-tempo.tick, tempo.nsPerQuarter)
	lo, carry := bits.Add64(lo, tempo.remainder, 0)
	hi += carry
	if hi < ppqn {
		ns, remainder := bits.Div64(hi, lo, ppqn)
		if ns <= uint64(math.MaxInt64-tempo.elapsed) {
			return tempo.elapsed + time.Duration(ns), remainder, nil
		}
	}
	return 0, 0, fmt.Errorf("MIDI timing is out of range")
}
