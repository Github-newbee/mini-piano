package desktop

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/iconpng"
	"github.com/vivaui/viva/gfx"

	"mini-piano/internal/audio"
	"mini-piano/internal/chart"
	"mini-piano/internal/piano"
)

//go:embed assets/mini-piano.png
var iconPNG []byte

type mode uint8

const (
	free mode = iota
	listen
	practice
	leadIn = 2 * time.Second
)

const minWidth, minHeight = 660, 288

var speeds = [...]float64{.5, .75, 1, 1.25, 1.5}
var programs = [...]uint8{0, 1, 4}
var toneNames = [...]string{"三角钢琴", "明亮钢琴", "电钢琴"}

// Keep the empty ID for settings saved when Twinkle was the sole built-in.
var builtins = [...]struct {
	id   string
	load func() chart.Song
}{
	{"", chart.Demo},
	{"builtin:night-cruise", chart.NightCruise},
}

func builtinIndex(id string) int {
	for i, song := range builtins {
		if song.id == id {
			return i
		}
	}
	return -1
}

type saved struct {
	Width, Height   int
	Origin          *gfx.Point
	Top, HideLabels bool
	Volume          float32
	Tone, Speed     int
	View            piano.View
	Paths           []string
	Selected        string
}

func loadSettings(path string) (saved, error) {
	s := saved{Width: 920, Height: 356, Volume: .7, Speed: 2, View: piano.View{Octave: 4}}
	data, err := os.ReadFile(path)
	if err == nil {
		var copy = s
		if err = json.Unmarshal(data, &copy); err == nil {
			s = copy
		}
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	s.Width, s.Height = max(s.Width, minWidth), max(s.Height, minHeight)
	s.Tone = min(max(s.Tone, 0), len(programs)-1)
	s.Speed = min(max(s.Speed, 0), len(speeds)-1)
	s.Volume = min(max(s.Volume, 0), 1)
	s.View.Octaves = min(max(s.View.Octaves, 0), 3)
	s.View.Octave = min(max(s.View.Octave, 0), 8-max(1, s.View.Octaves))
	return s, err
}

func writeSettings(path string, settings saved) error {
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".settings-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

type session struct {
	window                       *app.Window
	wake                         app.Invalidator
	sound                        *audio.Engine
	soundErr                     error
	settings                     saved
	mode                         mode
	song                         chart.Song
	game                         *chart.Practice
	events                       []audio.Event
	ends                         []time.Duration // running maximum end; lower bound for visible notes
	grade                        chart.Grade
	position                     time.Duration
	anchor                       time.Time
	playing, finished            bool
	status                       string
	loading                      bool
	failedPath                   string // library entry selected for browsing after a load error
	keyboard                     map[string]uint8
	pointers                     map[int32]uint8
	held                         [piano.Count]int
	pointerInside, keyboardTools bool
	spacePedal, latchPedal       bool
	dragControl                  gfx.ID
	dragPointer                  int32
	moveButton                   gfx.PointerButton
	moveStep                     func(gfx.PointerEvent)
	resizeFrom                   gfx.Rect
	scrubPosition                time.Duration
	scrubResume                  bool
}

// Run opens a native window even when the default audio device is unavailable.
func Run(path string) error {
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	configFile := filepath.Join(root, "MiniPiano", "settings.json")
	settings, settingsErr := loadSettings(configFile)
	s := &session{settings: settings, keyboard: make(map[string]uint8), pointers: make(map[int32]uint8)}
	explicit := path != ""
	selected := 0
	if !explicit {
		if i := builtinIndex(settings.Selected); i >= 0 {
			selected = i
		} else {
			path = settings.Selected
		}
	}
	s.setSong(builtins[selected].id, builtins[selected].load())
	if settingsErr != nil {
		s.status = "读取设置失败：" + settingsErr.Error()
	}
	if path != "" {
		abs, err := filepath.Abs(path)
		if err == nil {
			var song chart.Song
			song, err = chart.ReadFile(abs)
			if err == nil {
				s.addSong(abs, song)
				if explicit {
					s.setMode(listen)
				}
			}
		}
		if err != nil {
			if slices.Contains(s.settings.Paths, abs) {
				s.failedPath = abs
			}
			s.status = "打开曲目失败：" + err.Error()
		}
	}
	err = app.RunApplication(func(host *app.Application) error {
		cfg := s.config()
		icon, err := iconpng.Decode(iconPNG)
		if err != nil {
			return err
		}
		cfg.Icon = icon
		// Submit the first instrument frame after the native compositor is
		// attached. On Windows a transparent window can open without a paint region.
		cfg.Paint = func(c *gfx.Canvas, size gfx.Size) {
			if s.window != nil {
				s.paint(c, size)
			}
		}
		window, err := host.OpenWindow(cfg, &gfx.Canvas{})
		if err != nil {
			return err
		}
		s.window = window
		if s.settings.Top && !s.applyTop(true) {
			s.settings.Top = false
		}
		s.wake.Invalidate()
		go func() {
			engine, err := audio.Open()
			if !s.wake.Post(func() {
				s.sound, s.soundErr = engine, err
				if engine != nil {
					engine.SetVolume(s.settings.Volume)
					engine.SetProgram(programs[s.settings.Tone])
					engine.Sustain(s.spacePedal || s.latchPedal)
					for i, held := range s.held {
						if held > 0 {
							engine.NoteOn(uint8(i+piano.Low), 100)
						}
					}
					if s.playing && s.mode == listen {
						engine.Play(s.events, s.timeAt(time.Now()), s.speed())
					}
				}
			}) && engine != nil {
				engine.Close()
			}
		}()
		return nil
	})
	if s.sound != nil {
		s.sound.Close()
	}
	if err != nil {
		return err
	}
	return writeSettings(configFile, s.settings)
}

func (s *session) view() piano.View {
	if s.mode == free {
		return s.settings.View
	}
	return piano.View{}
}

func (s *session) speed() float64 { return speeds[s.settings.Speed] }

func (s *session) timeAt(now time.Time) time.Duration {
	if !s.playing {
		return s.position
	}
	return s.position + time.Duration(float64(now.Sub(s.anchor))*s.speed())
}

func (s *session) setSong(path string, song chart.Song) {
	s.failedPath = ""
	s.song = song
	s.settings.Selected = path
	s.ends = make([]time.Duration, len(song.Notes))
	var end time.Duration
	events := make([]audio.Event, 0, len(song.Notes)*2)
	for i, n := range song.Notes {
		stop := n.Start + n.Duration
		end = max(end, stop)
		s.ends[i] = end
		events = append(events, audio.Event{At: n.Start, Pitch: n.Pitch, Velocity: n.Velocity}, audio.Event{At: stop, Pitch: n.Pitch})
	}
	slices.SortStableFunc(events, func(a, b audio.Event) int {
		switch {
		case a.At < b.At:
			return -1
		case a.At > b.At:
			return 1
		}
		if a.Velocity == 0 && b.Velocity != 0 {
			return -1
		}
		if a.Velocity != 0 && b.Velocity == 0 {
			return 1
		}
		return 0
	})
	s.events = events
	s.reset(0)
}

func (s *session) addSong(path string, song chart.Song) {
	if !slices.Contains(s.settings.Paths, path) {
		s.settings.Paths = append(s.settings.Paths, path)
	}
	s.setSong(path, song)
}

func (s *session) reset(pos time.Duration) {
	s.playing, s.finished = false, false
	s.position = pos
	if s.sound != nil {
		s.sound.Stop()
	}
	s.game = chart.NewPractice(s.song)
	s.game.Seek(pos)
	s.grade = chart.Pending
}

func (s *session) setMode(m mode) {
	if m == s.mode {
		return
	}
	s.reset(0)
	s.mode = m
}

func (s *session) start(now time.Time) {
	if s.finished || s.position >= s.song.End {
		s.reset(0)
	}
	if s.mode == practice && s.position == 0 {
		s.position = -leadIn
	}
	s.playing, s.anchor = true, now
	if s.sound != nil && s.mode == listen {
		s.sound.Play(s.events, s.position, s.speed())
	}
}

func (s *session) pause(now time.Time) {
	s.position = s.timeAt(now)
	s.playing = false
	if s.sound != nil && s.mode == listen {
		s.sound.Stop()
	}
}

func (s *session) advance(now time.Time) {
	if !s.playing {
		return
	}
	pos := s.timeAt(now)
	end := s.song.End
	if s.mode == practice {
		s.game.Advance(pos, s.speed())
		end = max(end, s.song.Notes[len(s.song.Notes)-1].Start+time.Duration(float64(150*time.Millisecond)*s.speed())+1)
	}
	if pos >= end {
		s.position, s.playing, s.finished = s.song.End, false, true
	}
}

func (s *session) seek(pos time.Duration, now time.Time) {
	wasPlaying := s.playing
	s.reset(pos)
	if wasPlaying && pos < s.song.End {
		s.start(now)
	}
}

func (s *session) changeSpeed(now time.Time) {
	wasPlaying := s.playing
	if wasPlaying {
		if s.mode == practice {
			s.game.Advance(s.timeAt(now), s.speed())
		}
		s.pause(now)
	}
	s.settings.Speed = (s.settings.Speed + 1) % len(speeds)
	if wasPlaying {
		s.playing, s.anchor = true, now
		if s.sound != nil && s.mode == listen {
			s.sound.Play(s.events, s.position, s.speed())
		}
	}
}

func (s *session) applyTop(on bool) bool {
	if s.window == nil {
		return false
	}
	if err := s.window.SetAlwaysOnTop(on); err != nil {
		s.status = "无法设置窗口置顶：" + err.Error()
		return false
	}
	s.settings.Top = on
	return true
}

func (s *session) pickFile() {
	if s.loading {
		return
	}
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: "导入钢琴谱面", Filters: []app.FileFilter{
		{Name: "钢琴谱面 (MIDI / JSON)", Pattern: "*.mid;*.midi;*.json"},
	}})
	if err != nil && !errors.Is(err, app.ErrCanceled) {
		s.status = "打开文件选择器失败：" + err.Error()
	} else if len(paths) != 0 {
		s.openSong(paths[0], true)
	}
}

func (s *session) openSong(path string, imported bool) {
	if s.loading {
		return
	}
	if i := builtinIndex(path); i >= 0 && !imported {
		s.setSong(path, builtins[i].load())
		s.status = ""
		return
	}
	s.loading, s.status = true, "正在读取曲目…"
	go func() {
		abs, err := filepath.Abs(path)
		var song chart.Song
		if err == nil {
			song, err = chart.ReadFile(abs)
		}
		s.wake.Post(func() {
			s.loading = false
			if err != nil {
				s.failedPath = ""
				if slices.Contains(s.settings.Paths, abs) {
					s.failedPath = abs
				}
				s.status = fmt.Sprintf("无法打开 %s：%v", filepath.Base(path), err)
				return
			}
			s.addSong(abs, song)
			if s.mode == free {
				s.setMode(listen)
			}
			s.status = ""
			if imported {
				s.status = "已加入曲库：" + song.Title
			}
		})
	}()
}

func (s *session) libraryIndex() int {
	path := s.settings.Selected
	if s.failedPath != "" {
		path = s.failedPath
	}
	if i := builtinIndex(path); i >= 0 {
		return i
	}
	return slices.Index(s.settings.Paths, path) + len(builtins)
}

func (s *session) moveSong(delta int) {
	count := len(s.settings.Paths) + len(builtins)
	i := (s.libraryIndex() + delta + count) % count
	if i == s.libraryIndex() {
		return
	}
	if i < len(builtins) {
		s.openSong(builtins[i].id, false)
	} else {
		s.openSong(s.settings.Paths[i-len(builtins)], false)
	}
}

func (s *session) removeSong() {
	i := s.libraryIndex() - len(builtins)
	if i < 0 {
		return
	}
	removed := s.settings.Paths[i]
	s.settings.Paths = slices.Delete(s.settings.Paths, i, i+1)
	s.failedPath = ""
	if removed == s.settings.Selected {
		s.setSong("", chart.Demo())
	}
	s.status = "已从曲库移除，原文件未删除"
}

func cleanTitle(s string) string { return strings.Join(strings.Fields(s), " ") }
