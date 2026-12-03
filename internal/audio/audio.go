// Package audio plays SoundFont instruments through the native audio device.
package audio

import (
	"compress/gzip"
	"embed"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"sync"
	"time"

	"github.com/ebitengine/oto/v3"
	"github.com/sinshu/go-meltysynth/meltysynth"
)

const (
	sampleRate = 48000
	blockSize  = 64
	frameBytes = 8 // Stereo float32 PCM.

	liveChannel      = 0
	transportChannel = 1
)

//go:embed FluidR3-Pianos.sf2.gz FluidR3-Pianos.LICENSE.txt
var soundFontFiles embed.FS

var loadSoundFont = sync.OnceValues(func() (*meltysynth.SoundFont, error) {
	f, err := soundFontFiles.Open("FluidR3-Pianos.sf2.gz")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return meltysynth.NewSoundFont(fullReader{r})
})

// MeltySynth reads fixed-size SoundFont fields with Read instead of ReadFull.
type fullReader struct{ r io.Reader }

func (r fullReader) Read(p []byte) (int, error) { return io.ReadFull(r.r, p) }

// Oto permits only one context in a process, even across engine lifetimes.
var outputContext = sync.OnceValues(func() (*oto.Context, error) {
	ctx, ready, err := oto.NewContext(&oto.NewContextOptions{
		SampleRate:   sampleRate,
		ChannelCount: 2,
		Format:       oto.FormatFloat32LE,
		BufferSize:   12 * time.Millisecond,
	})
	if err != nil {
		return nil, err
	}
	<-ready
	return ctx, ctx.Err()
})

// Engine owns the live keyboard and the independently buffered chart transport.
// Its methods are safe to call concurrently.
type Engine struct {
	mu       sync.Mutex
	ctx      *oto.Context
	live     *pcmReader
	keyboard *oto.Player
	volume   float32
	err      error

	transportSynth *meltysynth.Synthesizer
	transport      *pcmReader
	playback       *oto.Player
	revision       uint64
}

// Open loads the embedded piano sounds and starts native audio output.
func Open() (*Engine, error) {
	font, err := loadSoundFont()
	if err != nil {
		return nil, fmt.Errorf("load embedded SoundFont: %w", err)
	}
	live, err := newSynth(font)
	if err != nil {
		return nil, err
	}
	transport, err := newSynth(font)
	if err != nil {
		return nil, err
	}
	ctx, err := outputContext()
	if err != nil {
		return nil, fmt.Errorf("open audio output: %w", err)
	}
	e := &Engine{
		ctx:            ctx,
		live:           &pcmReader{synth: live},
		volume:         1,
		transportSynth: transport,
	}
	e.keyboard = e.newPlayer(e.live)
	if err := e.Err(); err != nil {
		e.Close()
		return nil, err
	}
	return e, nil
}

func newSynth(font *meltysynth.SoundFont) (*meltysynth.Synthesizer, error) {
	return meltysynth.NewSynthesizer(font, &meltysynth.SynthesizerSettings{
		SampleRate:       sampleRate,
		BlockSize:        blockSize,
		MaximumPolyphony: 96,
	})
}

func (e *Engine) newPlayer(r *pcmReader) *oto.Player {
	p := e.ctx.NewPlayer(r)
	p.SetBufferSize(12 * blockSize * frameBytes) // 16 ms ahead of the device.
	p.SetVolume(float64(e.volume))
	p.Play()
	return p
}

func (e *Engine) NoteOn(pitch, velocity uint8) {
	e.live.message(0x90, int32(pitch), int32(min(velocity, 127)))
}

func (e *Engine) NoteOff(pitch uint8) {
	e.live.message(0x80, int32(pitch), 0)
}

func (e *Engine) Sustain(down bool) {
	var value int32
	if down {
		value = 127
	}
	e.live.message(0xB0, 64, value)
}

// AllOff silences the live keyboard and clears its sustain pedal.
func (e *Engine) AllOff() {
	e.live.mu.Lock()
	defer e.live.mu.Unlock()
	if !e.live.closed {
		e.live.synth.NoteOffAllChannel(liveChannel, true)
		e.live.synth.ProcessMidiMessage(liveChannel, 0xB0, 64, 0)
	}
}

// SetProgram selects a GM program for subsequent live notes.
func (e *Engine) SetProgram(program uint8) {
	e.live.message(0xC0, int32(program), 0)
}

// SetVolume sets the output volume for both the keyboard and the transport.
func (e *Engine) SetVolume(volume float32) {
	if math.IsNaN(float64(volume)) {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.volume = max(0, min(1, volume))
	if e.keyboard != nil {
		e.keyboard.SetVolume(float64(e.volume))
	}
	if e.playback != nil {
		e.playback.SetVolume(float64(e.volume))
	}
}

// Event is a note transition on the chart timeline. Velocity zero ends a note.
type Event struct {
	At              time.Duration
	Pitch, Velocity uint8
}

// Play replaces the current chart playback. The caller must keep events immutable
// until playback stops. Events must be stably sorted by At.
func (e *Engine) Play(events []Event, position time.Duration, speed float64) {
	if speed <= 0 || math.IsNaN(speed) || math.IsInf(speed, 0) {
		e.Stop()
		return
	}
	e.mu.Lock()
	if e.keyboard == nil {
		e.mu.Unlock()
		return
	}
	e.stop()
	revision := e.revision
	e.mu.Unlock()

	// Seeking can scan a large chart. Keep the control lock free and let any
	// newer Stop, Play, or Close retire this request before it reaches Oto.
	track := seek(events, position, speed)
	e.mu.Lock()
	defer e.mu.Unlock()
	if revision != e.revision {
		return
	}
	e.transport = &pcmReader{synth: e.transportSynth}
	e.transport.start(track)
	e.playback = e.newPlayer(e.transport)
}

// Stop drops the transport's queued PCM and stops chart playback, not the keyboard.
func (e *Engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stop()
}

func (e *Engine) stop() {
	e.revision++
	if e.playback == nil {
		return
	}
	// A new player on Play prevents already queued transport PCM from returning
	// after a seek/resume. The separate live player keeps its queued samples.
	e.playback.Pause()
	e.transport.close()
	e.rememberError(e.playback)
	e.playback, e.transport = nil, nil
}

// Err reports output errors, including errors that occur after opening the device.
// It does not detect hardware silence if Oto selected its Windows null backend.
func (e *Engine) Err() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return fmt.Errorf("audio output: %w", err)
	}
	e.rememberError(e.keyboard)
	e.rememberError(e.playback)
	return e.err
}

func (e *Engine) rememberError(p *oto.Player) {
	if e.err == nil && p != nil {
		e.err = p.Err()
	}
}

// Close stops both streams and is safe to call more than once.
func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.keyboard == nil {
		return
	}
	e.stop()
	e.keyboard.Pause()
	e.live.close()
	e.rememberError(e.keyboard)
	e.keyboard = nil
	e.transportSynth = nil
}

// The device consumes PCM from its own goroutines; no UI clock or polling is needed.
// Each synthesizer has just one active reader. The mutex orders live controls (and
// retirement of an old transport reader) against rendering.
type pcmReader struct {
	mu      sync.Mutex
	synth   *meltysynth.Synthesizer
	track   schedule
	closed  bool
	left    [blockSize]float32
	right   [blockSize]float32
	block   [blockSize * frameBytes]byte
	pending []byte
}

// start initializes a new transport reader before giving it to Oto.
func (r *pcmReader) start(track schedule) {
	r.track = track
	r.synth.Reset()
	for pitch, key := range track.keys {
		if key.count != 0 {
			r.synth.NoteOn(transportChannel, int32(pitch), int32(key.velocity))
		}
	}
}

func (r *pcmReader) message(command, key, value int32) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.closed {
		r.synth.ProcessMidiMessage(liveChannel, command, key, value)
	}
}

func (r *pcmReader) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	r.track = schedule{}
	r.synth = nil
}

func (r *pcmReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, io.EOF
	}
	for out := p; len(out) != 0; {
		if len(r.pending) == 0 {
			if !r.track.advance(r.synth) {
				return len(p) - len(out), io.EOF
			}
			r.synth.Render(r.left[:], r.right[:])
			for i := range r.left {
				binary.LittleEndian.PutUint32(r.block[frameBytes*i:], math.Float32bits(r.left[i]))
				binary.LittleEndian.PutUint32(r.block[frameBytes*i+4:], math.Float32bits(r.right[i]))
			}
			r.pending = r.block[:]
		}
		n := copy(out, r.pending)
		r.pending = r.pending[n:]
		out = out[n:]
	}
	return len(p), nil
}

type schedule struct {
	remaining  []Event
	position   time.Duration
	speed      float64
	frames     int64
	tailFrames int
	keys       [128]pressedKey
}

type pressedKey struct {
	count    int
	velocity uint8
}

func (k *pressedKey) update(velocity uint8) {
	if velocity != 0 {
		k.count++
		k.velocity = min(velocity, 127)
	} else if k.count > 0 {
		k.count--
	}
}

func seek(events []Event, position time.Duration, speed float64) schedule {
	s := schedule{position: position, speed: speed}
	// Events exactly at the seek point are included before reattacking any held
	// keys so a note ending at the seek point does not briefly play again.
	for len(events) > 0 && events[0].At <= position {
		e := events[0]
		if e.Pitch < 128 {
			s.keys[e.Pitch].update(e.Velocity)
		}
		events = events[1:]
	}
	s.remaining = events
	return s
}

func (s *schedule) advance(synth *meltysynth.Synthesizer) bool {
	if s.speed == 0 {
		return true // The live reader has no chart clock or end.
	}
	// Compare products rather than rounding nanoseconds per sample. Events are
	// dispatched at the first synth block at or after their target audio frame.
	elapsed := float64(s.frames) * float64(time.Second) * s.speed
	for len(s.remaining) > 0 && (float64(s.remaining[0].At)-float64(s.position))*sampleRate <= elapsed {
		e := s.remaining[0]
		if e.Pitch < 128 {
			key := &s.keys[e.Pitch]
			key.update(e.Velocity)
			// Overlapping instances of a pitch may retrigger, but MeltySynth's
			// note-off silences all voices for that pitch on this MIDI channel.
			if e.Velocity != 0 || key.count == 0 {
				synth.NoteOn(transportChannel, int32(e.Pitch), int32(min(e.Velocity, 127)))
			}
		}
		s.remaining = s.remaining[1:]
	}
	s.frames += blockSize
	if len(s.remaining) == 0 {
		s.remaining = nil
		if s.tailFrames >= sampleRate {
			return false
		}
		s.tailFrames += blockSize // Let the last note's release ring before EOF.
	}
	return true
}
