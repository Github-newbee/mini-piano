package audio

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"testing"
	"time"
)

func offlinePCM(t *testing.T) *pcmReader {
	t.Helper()
	font, err := loadSoundFont()
	if err != nil {
		t.Fatal(err)
	}
	synth, err := newSynth(font)
	if err != nil {
		t.Fatal(err)
	}
	return &pcmReader{synth: synth}
}

func render(t *testing.T, r *pcmReader, blocks int) []byte {
	t.Helper()
	pcm := make([]byte, blocks*blockSize*frameBytes)
	if _, err := io.ReadFull(r, pcm); err != nil {
		t.Fatal(err)
	}
	return pcm
}

func energy(pcm []byte) float64 {
	var total float64
	for len(pcm) > 0 {
		sample := float64(math.Float32frombits(binary.LittleEndian.Uint32(pcm)))
		total += sample * sample
		pcm = pcm[4:]
	}
	return total
}

func TestEmbeddedPianoChordAndSustainRelease(t *testing.T) {
	r := offlinePCM(t)
	ref := offlinePCM(t)
	e := Engine{live: r}
	e.Sustain(true)
	for _, key := range []uint8{60, 64, 67} {
		e.NoteOn(key, 96)
		ref.synth.NoteOn(liveChannel, int32(key), 96)
	}
	if got := energy(render(t, r, 100)); !(got > 0.01) {
		t.Fatalf("sampled piano attack energy = %g", got)
	}
	render(t, ref, 100)
	for _, key := range []uint8{60, 64, 67} {
		e.NoteOff(key)
	}
	if !bytes.Equal(render(t, r, 192), render(t, ref, 192)) {
		t.Fatal("pedal must keep the chord sounding after keys are released")
	}
	e.Sustain(false)
	render(t, r, 375)
	render(t, ref, 375)
	got, held := energy(render(t, r, 32)), energy(render(t, ref, 32))
	if !(got < held/20) {
		t.Fatalf("released chord energy = %g, keys still held = %g", got, held)
	}
}

func TestSeekBoundaryAndPlaybackSpeed(t *testing.T) {
	cursor := time.Second
	events := []Event{
		{0, 60, 98},
		{0, 64, 88},
		{cursor - time.Millisecond, 64, 91},
		{cursor, 60, 0},
		{cursor, 67, 92},
		{cursor + 64*time.Millisecond, 64, 0},
		{cursor + 128*time.Millisecond, 64, 0},
		{cursor + 128*time.Millisecond, 67, 0},
		{cursor + 128*time.Millisecond, 69, 105},
	}
	r := offlinePCM(t)
	r.start(seek(events, cursor, 2))
	want := offlinePCM(t)
	want.synth.NoteOn(transportChannel, 64, 91)
	want.synth.NoteOn(transportChannel, 67, 92)
	// 128 ms of chart time takes 64 ms, exactly 48 synth blocks at 2x.
	if !bytes.Equal(render(t, r, 48), render(t, want, 48)) {
		t.Fatal("seek must keep held 64 and start 67 without reattacking ending 60; future events must not play early")
	}
	want.synth.NoteOff(transportChannel, 64)
	want.synth.NoteOff(transportChannel, 67)
	want.synth.NoteOn(transportChannel, 69, 105)
	if !bytes.Equal(render(t, r, 8), render(t, want, 8)) {
		t.Fatal("transport events did not fire at the expected 2x audio frame")
	}
}
