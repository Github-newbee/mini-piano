package chart

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestMIDIFormatOneTempoZeroVelocityOverlapAndChord(t *testing.T) {
	tempoTrack := []byte{
		0, 0xff, 3, 4, 'T', 'e', 's', 't',
		0x83, 0x60, 0xff, 0x51, 3, 0x0f, 0x42, 0x40, // tick 480: 60 BPM
		0, 0xff, 0x2f, 0,
	}
	pianoTrack := []byte{
		0, 0x90, 60, 90,
		0, 48, 70, // running status: simultaneous lower note
		0, 0x99, 36, 100, // percussion
		0, 0x90, 109, 100, // above the piano range
		0, 0x90, 20, 100, // below the piano range
		0, 0xf0, 3, 0x7d, 1, 0xf7, // vendor SysEx
		0, 0xff, 0x7f, 2, 0x7d, 1, // vendor meta event
		0x81, 0x70, 0x90, 60, 80, // tick 240: overlapping C4
		0x81, 0x70, 60, 0, // tick 480: zero-velocity release of first C4
		0, 0x80, 48, 33,
		0x81, 0x70, 60, 42, // tick 720: release of second C4
		0, 0x89, 36, 0,
		0, 0x80, 109, 0,
		0, 0x80, 20, 0,
		0x83, 0x60, 0xff, 0x2f, 0, // trailing silence is not part of End
	}
	song, err := ReadFile(writeChart(t, "piano.MIDI", midiBytes(1, 480, tempoTrack, pianoTrack)))
	if err != nil {
		t.Fatal(err)
	}
	want := []Note{
		{Pitch: 60, Velocity: 90, Duration: 500 * time.Millisecond, Hand: Right},
		{Pitch: 48, Velocity: 70, Duration: 500 * time.Millisecond, Hand: Left},
		{Pitch: 60, Velocity: 80, Start: 250 * time.Millisecond, Duration: 750 * time.Millisecond, Hand: Right},
	}
	if song.Title != "Test" || song.End != time.Second || !slices.Equal(song.Notes, want) {
		t.Fatalf("got %+v, want Test, end 1s, notes %+v", song, want)
	}
}

func TestMIDIFormatZeroDefaultTempoAndLastNoteEnd(t *testing.T) {
	track := []byte{
		0, 0x90, 21, 100,
		240>>7 | 0x80, 240 & 0x7f, 0x90, 108, 75,
		120, 0x80, 108, 0,
		120, 0x80, 21, 0,
		0, 0x90, 64, 100, // an unmatched start does not invent a duration
		0, 0xff, 0x2f, 0,
	}
	song, err := ReadFile(writeChart(t, "filename.mid", midiBytes(0, 480, track)))
	if err != nil {
		t.Fatal(err)
	}
	want := []Note{
		{Pitch: 21, Velocity: 100, Duration: 500 * time.Millisecond, Hand: Left},
		{Pitch: 108, Velocity: 75, Start: 250 * time.Millisecond, Duration: 125 * time.Millisecond, Hand: Right},
	}
	if song.Title != "filename" || song.End != 500*time.Millisecond || !slices.Equal(song.Notes, want) {
		t.Fatalf("got %+v, want filename, end 500ms, notes %+v", song, want)
	}
}

func TestMIDIRejectsUnsupportedAndEmptyCharts(t *testing.T) {
	end := []byte{0, 0xff, 0x2f, 0}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"smpte", midiBytes(0, 0xe728, end)},
		{"format-two", midiBytes(2, 480, end)},
		{"no-playable-notes", midiBytes(0, 480, end)},
		{"missing-track-end", midiBytes(0, 480, []byte{0, 0x90, 60, 80, 120, 0x80, 60, 0})},
		{"malformed", []byte("not MIDI")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReadFile(writeChart(t, tc.name+".mid", tc.data)); err == nil {
				t.Fatal("expected invalid MIDI to be rejected")
			}
		})
	}
}

func TestBrowserJSONCompatibilityAndEnd(t *testing.T) {
	data := []byte(`{"version":1.0,"title":"  和弦  ","notes":[
		{"time":0.5,"midi":67,"duration":0.125},
		{"time":0,"midi":48,"duration":1.75},
		{"time":0,"midi":60,"duration":0.25}
	]}`)
	song, err := ReadFile(writeChart(t, "browser.json", data))
	if err != nil {
		t.Fatal(err)
	}
	want := []Note{
		{Pitch: 48, Velocity: 80, Duration: 1750 * time.Millisecond, Hand: Left},
		{Pitch: 60, Velocity: 80, Duration: 250 * time.Millisecond, Hand: Right},
		{Pitch: 67, Velocity: 80, Start: 500 * time.Millisecond, Duration: 125 * time.Millisecond, Hand: Right},
	}
	if song.Title != "和弦" || song.End != 1750*time.Millisecond || !slices.Equal(song.Notes, want) {
		t.Fatalf("got %+v, want 和弦, end 1.75s, notes %+v", song, want)
	}
}

func TestBrowserJSONValidation(t *testing.T) {
	for _, tc := range []struct{ name, data string }{
		{"version", `{"version":2,"title":"Test","notes":[{"time":0,"midi":60,"duration":1}]}`},
		{"title", `{"version":1,"title":"  ","notes":[{"time":0,"midi":60,"duration":1}]}`},
		{"no-notes", `{"version":1,"title":"Test","notes":[]}`},
		{"missing-time", `{"version":1,"title":"Test","notes":[{"midi":60,"duration":1}]}`},
		{"out-of-range-pitch", `{"version":1,"title":"Test","notes":[{"time":0,"midi":109,"duration":1}]}`},
		{"fractional-pitch", `{"version":1,"title":"Test","notes":[{"time":0,"midi":60.1,"duration":1}]}`},
		{"negative-time", `{"version":1,"title":"Test","notes":[{"time":-1,"midi":60,"duration":1}]}`},
		{"zero-duration", `{"version":1,"title":"Test","notes":[{"time":0,"midi":60,"duration":0}]}`},
		{"overflow-end", `{"version":1,"title":"Test","notes":[{"time":5000000000,"midi":60,"duration":5000000000}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReadFile(writeChart(t, tc.name+".json", []byte(tc.data))); err == nil {
				t.Fatal("expected invalid JSON chart to be rejected")
			}
		})
	}
}

func TestDemoReturnsIndependentTwinkleChart(t *testing.T) {
	song := Demo()
	if song.Title != "小星星" || song.End != 34114*time.Millisecond || len(song.Notes) != 42 {
		t.Fatalf("unexpected example %q: %d notes, end %v", song.Title, len(song.Notes), song.End)
	}
	song.Notes[0].Pitch = 108
	if pitch := Demo().Notes[0].Pitch; pitch != 60 {
		t.Fatalf("earlier caller changed demo pitch to %d", pitch)
	}
}

func midiBytes(format, ppqn uint16, tracks ...[]byte) []byte {
	data := []byte("MThd\x00\x00\x00\x06")
	data = binary.BigEndian.AppendUint16(data, format)
	data = binary.BigEndian.AppendUint16(data, uint16(len(tracks)))
	data = binary.BigEndian.AppendUint16(data, ppqn)
	for _, track := range tracks {
		data = append(data, "MTrk"...)
		data = binary.BigEndian.AppendUint32(data, uint32(len(track)))
		data = append(data, track...)
	}
	return data
}

func writeChart(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
