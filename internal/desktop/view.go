package desktop

import (
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"github.com/vivaui/viva/gfx"

	"mini-piano/internal/chart"
	"mini-piano/internal/piano"
)

var (
	paper     = gfx.RGB(245, 245, 245)
	ink       = gfx.RGB(25, 25, 25)
	muted     = gfx.RGB(84, 84, 84)
	rule      = gfx.RGB(195, 195, 195)
	parchment = gfx.RGB(235, 235, 235)
	whiteKey  = gfx.RGB(255, 255, 255)
	blackKey  = gfx.RGB(0, 0, 0)
	dark      = gfx.RGB(34, 34, 34)
	panel     = gfx.Color{Red: .92, Green: .92, Blue: .92, Alpha: .95}
	brass     = gfx.RGB(231, 186, 118)
	felt      = gfx.RGB(28, 47, 40)
	feltRule  = gfx.RGB(51, 74, 62)
	mint      = gfx.RGB(185, 219, 173)
	forest    = gfx.RGB(46, 87, 60)
	whiteDown = gfx.RGB(209, 209, 209)
	blackDown = gfx.RGB(73, 73, 73)
	alert     = gfx.RGB(150, 57, 30)
)

var (
	closeGlyph  = gfx.NewPath(12, 12, gfx.MoveTo(1, 1), gfx.LineTo(11, 11), gfx.MoveTo(11, 1), gfx.LineTo(1, 11))
	moveGlyph   = gfx.NewPath(14, 10, gfx.MoveTo(0, 2), gfx.LineTo(14, 2), gfx.MoveTo(0, 5), gfx.LineTo(14, 5), gfx.MoveTo(0, 8), gfx.LineTo(14, 8))
	resizeGlyph = gfx.NewPath(12, 12, gfx.MoveTo(0, 11), gfx.LineTo(11, 0), gfx.MoveTo(6, 11), gfx.LineTo(11, 6))
)

const headerY, toolsY = 12, 60

func rect(x, y, w, h float32) gfx.Rect { return gfx.Rect{X: x, Y: y, Width: w, Height: h} }

func fraction(x float32, r gfx.Rect) float32 { return min(max((x-r.X)/r.Width, 0), 1) }

type layout struct {
	keys, roll, volume, progress gfx.Rect
}

func geometry(size gfx.Size, m mode) layout {
	bottom := size.Height - 32
	keysTop := float32(116)
	if m != free {
		keysTop = max(182, bottom-min(174, (bottom-128)*.46))
	}
	return layout{
		keys:     rect(16, keysTop, size.Width-32, bottom-keysTop),
		roll:     rect(16, 125, size.Width-32, keysTop-125),
		volume:   rect(size.Width-162, headerY, 108, 32),
		progress: rect(16, 98, size.Width-132, 23),
	}
}

func (s *session) paint(c *gfx.Canvas, size gfx.Size) {
	c.RequestFocus(gfx.Item(keybed))
	now := time.Now()
	pos := s.timeAt(now)
	if s.dragControl == gfx.Item(seekSlider) {
		pos = s.scrubPosition
	}
	g := geometry(size, s.mode)
	view := s.view()
	keys := piano.Layout(g.keys, view)
	if s.mode != free {
		s.drawRoll(c, g.roll, &keys, pos)
	}
	s.drawPiano(c, g.keys, &keys, view)
	tools := s.pointerInside || s.keyboardTools || !s.dragControl.IsZero()
	if tools {
		c.Rounded(rect(16, headerY, size.Width-32, toolsY+32-headerY), 6, panel)
		s.drawToolbar(c, size, g, now, pos)
	}
	if tools || s.mode == practice {
		c.Rounded(rect(16, size.Height-29, size.Width-32, 23), 4, panel)
		s.drawFooter(c, size)
	}
	if s.pointerInside || s.dragControl == gfx.Item(resizeHandle) {
		chromeIcon(c, resizeHandle, rect(size.Width-42, size.Height-29, 26, 23), "调整窗口大小", resizeGlyph, gfx.PointerCursorResizeNWSE)
	}
	if s.pointerInside && chromeIcon(c, closeButton, rect(size.Width-48, headerY, 32, 32), "关闭钢琴", closeGlyph, gfx.PointerCursorHand) && s.window != nil {
		s.wake.Post(s.window.Close)
	}
	if s.playing {
		c.RequestFrameIn(time.Second / 60)
	}
}

func (s *session) drawToolbar(c *gfx.Canvas, size gfx.Size, g layout, now time.Time, pos time.Duration) {
	for i, name := range [...]string{"自由弹奏", "曲目试听", "跟弹练习"} {
		if button(c, freeButton+i, rect(16+float32(i)*90, headerY, 86, 32), name, s.mode == mode(i), false) {
			s.setMode(mode(i))
			c.RequestFocusOnce(gfx.Item(keybed))
		}
	}
	if beginNativeMove != nil {
		chromeIcon(c, moveHandle, rect(290, headerY, 30, 32), "拖动窗口（也可按住鼠标滚轮）", moveGlyph, gfx.PointerCursorGrabbing)
	}
	if button(c, importButton, rect(size.Width-332, headerY, 90, 32), "导入曲目", false, s.loading) {
		s.wake.Post(s.pickFile)
		c.RequestFocusOnce(gfx.Item(keybed))
	}
	if button(c, topButton, rect(size.Width-236, headerY, 68, 32), "窗口置顶", s.settings.Top, false) {
		s.applyTop(!s.settings.Top)
	}
	slider(c, volumeSlider, g.volume, "音量", s.settings.Volume)
	if s.mode == free {
		view := s.view()
		name := "88 键"
		if view.Octaves != 0 {
			name = fmt.Sprintf("%d 个八度", view.Octaves)
		}
		if button(c, rangeButton, rect(16, toolsY, 98, 32), name, true, false) {
			s.settings.View.Octaves = (view.Octaves + 1) % 4
			s.moveOctave(0)
			c.RequestFocusOnce(gfx.Item(keybed))
		}
		limit := 8 - max(1, view.Octaves)
		if button(c, octaveDown, rect(122, toolsY, 58, 32), "低八度", false, view.Octaves == 0 || view.Octave == 0) {
			s.moveOctave(-1)
			c.RequestFocusOnce(gfx.Item(keybed))
		}
		if button(c, octaveUp, rect(184, toolsY, 58, 32), "高八度", false, view.Octaves == 0 || view.Octave == limit) {
			s.moveOctave(1)
			c.RequestFocusOnce(gfx.Item(keybed))
		}
		if button(c, toneButton, rect(258, toolsY, 100, 32), toneNames[s.settings.Tone], false, false) {
			s.settings.Tone = (s.settings.Tone + 1) % len(programs)
			if s.sound != nil {
				s.sound.SetProgram(programs[s.settings.Tone])
			}
			c.RequestFocusOnce(gfx.Item(keybed))
		}
		if button(c, pedalButton, rect(364, toolsY, 80, 32), "延音踏板", s.spacePedal || s.latchPedal, false) {
			s.latchPedal = !s.latchPedal
			s.pedal()
			c.RequestFocusOnce(gfx.Item(keybed))
		}
		if button(c, labelsButton, rect(450, toolsY, 80, 32), "键位提示", !s.settings.HideLabels, false) {
			s.settings.HideLabels = !s.settings.HideLabels
		}
		lo, hi := view.Range()
		title := piano.Name(uint8(lo)) + " — " + piano.Name(uint8(hi))
		label(c, title, rect(542, toolsY, size.Width-558, 32), 13, ink)
		return
	}

	count := len(s.settings.Paths) + len(builtins)
	if button(c, previousButton, rect(16, toolsY, 54, 32), "上一首", false, count == 1 || s.loading) {
		s.moveSong(-1)
	}
	if button(c, nextButton, rect(74, toolsY, 54, 32), "下一首", false, count == 1 || s.loading) {
		s.moveSong(1)
	}
	if button(c, removeButton, rect(134, toolsY, 52, 32), "移除", false, s.libraryIndex() < len(builtins) || s.loading) {
		s.removeSong()
	}
	title := cleanTitle(s.song.Title)
	if s.failedPath != "" {
		title = filepath.Base(s.failedPath) + "（无法打开）"
	}
	caption := fmt.Sprintf("%d/%d  %s", s.libraryIndex()+1, count, title)
	fitLabel(c, caption, rect(196, toolsY, size.Width-470, 32), 17, ink)
	playName := "播放"
	if s.mode == practice {
		playName = "开始跟弹"
	}
	if s.playing {
		playName = "暂停"
	} else if s.finished {
		playName = "再来一次"
	} else if s.position != 0 {
		playName = "继续"
	}
	if button(c, playButton, rect(size.Width-260, toolsY, 96, 32), playName, true, false) {
		if s.playing {
			s.pause(now)
		} else {
			s.start(now)
		}
		c.RequestFocusOnce(gfx.Item(keybed))
	}
	if button(c, resetButton, rect(size.Width-158, toolsY, 62, 32), "回开头", false, false) {
		s.reset(0)
		c.RequestFocusOnce(gfx.Item(keybed))
	}
	if button(c, speedButton, rect(size.Width-90, toolsY, 74, 32), fmt.Sprintf("%g×", s.speed()), false, false) {
		s.changeSpeed(now)
		c.RequestFocusOnce(gfx.Item(keybed))
	}
	slider(c, seekSlider, g.progress, "播放进度", float32(float64(clampTime(pos, s.song.End))/float64(s.song.End)))
	label(c, clock(pos)+" / "+clock(s.song.End), rect(size.Width-107, 98, 91, 23), 12, muted)
}

func (s *session) drawPiano(c *gfx.Canvas, bounds gfx.Rect, k *piano.Keyboard, v piano.View) {
	c.Fill(bounds, blackKey)
	for _, black := range [...]bool{false, true} {
		for n := k.Low; n <= k.High; n++ {
			key := k.Keys[n-piano.Low]
			if key.Black != black {
				continue
			}
			r := key.Rect
			r.Width -= 1
			pressed := s.held[n-piano.Low] > 0
			fill, text := whiteKey, blackKey
			if black {
				fill, text = blackKey, whiteKey
				if pressed {
					fill = blackDown
				}
			} else if pressed {
				fill = whiteDown
			}
			c.Fill(r, fill)
			if !black && n%12 == 0 && r.Width >= 15 {
				c.LabelCenter(piano.Name(uint8(n)), rect(r.X, r.Y+r.Height-22, r.Width, 19), gfx.TextStyle{Size: min(11, r.Width-3), Color: ink})
			}
			if shortcut, shift := v.Shortcut(uint8(n)); !s.settings.HideLabels && shortcut != "" && r.Width >= 7 {
				if shift && r.Width >= 22 {
					shortcut = "⇧" + shortcut
				}
				y := r.Y + r.Height - 23
				if !black && n%12 == 0 {
					y -= 17
				}
				c.LabelCenter(shortcut, rect(r.X, y, r.Width, 18), gfx.TextStyle{Size: min(12, r.Width-1), Color: text, Weight: 600})
				if shift && r.Width < 22 {
					c.Fill(rect(r.X+r.Width/2-2, y-2, 4, 2), text)
				}
			}
		}
	}
	c.Fill(rect(bounds.X, bounds.Y, bounds.Width, 2), blackKey)
	id := gfx.Item(keybed)
	c.HitWithOptions(id, bounds, "钢琴键盘", gfx.HitOptions{Role: gfx.RoleTerminal, Hint: "按键弹奏，空格延音"})
	if c.Focused() == id {
		c.RoundedOutline(bounds, 2, 1, dark)
	}
}

func (s *session) drawRoll(c *gfx.Canvas, r gfx.Rect, keys *piano.Keyboard, pos time.Duration) {
	c.Fill(r, felt)
	hitLine := r.Y + r.Height - 2
	window := 2400 * time.Millisecond
	scale := float64(r.Height-2) / float64(window)
	c.Clip(r)
	for n := 24; n <= piano.High; n += 12 {
		x := keys.Keys[n-piano.Low].Rect.X
		c.Fill(rect(x, r.Y, 1, r.Height), feltRule)
	}
	first := sort.Search(len(s.ends), func(i int) bool { return s.ends[i] >= pos })
	for i := first; i < len(s.song.Notes); i++ {
		n := s.song.Notes[i]
		if n.Start > pos+window {
			break
		}
		if n.Start+n.Duration < pos {
			continue
		}
		key := keys.Keys[n.Pitch-piano.Low].Rect
		y := hitLine - float32(float64(n.Start-pos)*scale)
		h := max(5, float32(float64(n.Duration)*scale))
		col := mint
		if n.Hand == chart.Left {
			col = brass
		}
		if s.mode == practice && s.game.Result(i) != chart.Pending {
			col.Alpha = .45
		}
		c.Rounded(rect(key.X+1, y-h, max(2, key.Width-2), h), 2, col)
	}
	c.Fill(rect(r.X, hitLine, r.Width, 2), brass)
	if pos < 0 && s.mode == practice {
		n := 1
		if pos < -time.Second {
			n = 2
		}
		badge := rect(r.X+r.Width/2-24, r.Y+r.Height/2-18, 48, 36)
		c.Rounded(badge, 5, dark)
		c.LabelCenter(fmt.Sprint(n), badge, gfx.TextStyle{Size: 22, Color: whiteKey, Weight: 600})
	}
	c.Unclip()
}

func (s *session) drawFooter(c *gfx.Canvas, size gfx.Size) {
	left := "点按或滑奏  ·  空格延音  ·  右半键盘按住 Shift"
	if s.view().Octaves != 0 {
		left = "A W S E D F T G Y H U J K  ·  方向键切换八度  ·  空格延音"
	}
	if s.mode != free {
		left = "左手：金色  /  右手：绿色"
	}
	if s.mode == practice {
		stats := s.game.Stats()
		grade := "按下音符底端到达判定线的对应琴键"
		if s.grade != chart.Pending {
			grade = s.grade.String()
		}
		if s.finished {
			grade = "练习完成"
		}
		left = fmt.Sprintf("%s  |  %d 分  ·  命中 %d/%d  ·  漏音 %d  ·  连击 %d  ·  最佳 %d", grade, stats.Score, stats.Hits, stats.Total, stats.Misses, stats.Combo, stats.Best)
	}
	status, statusColor := s.status, muted
	if s.soundErr != nil {
		status, statusColor = "无音频设备", alert
		if s.status != "" {
			status = s.status + " · " + status
		}
	} else if s.sound == nil {
		if status == "" {
			status = "正在加载钢琴音色…"
		}
	} else if err := s.sound.Err(); err != nil {
		status, statusColor = "音频输出中断："+err.Error(), alert
	}
	const leftPad, rightPad = 24, 46
	if status == "" {
		fitLabel(c, left, rect(leftPad, size.Height-29, size.Width-leftPad-rightPad, 23), 12, muted)
		return
	}
	statusWidth := min(max(100, c.TextWidth(status, 12)+6), size.Width*.55)
	fitLabel(c, left, rect(leftPad, size.Height-29, size.Width-leftPad-rightPad-8-statusWidth, 23), 12, muted)
	fitLabel(c, status, rect(size.Width-rightPad-statusWidth, size.Height-29, statusWidth, 23), 12, statusColor)
}

func button(c *gfx.Canvas, id int, r gfx.Rect, name string, active, disabled bool) bool {
	hit := gfx.Item(id)
	bg, fg, border := parchment, ink, rule
	switch {
	case disabled:
		bg, fg = paper, muted
	case active:
		bg, fg, border = dark, whiteKey, dark
	case c.Hovered() == hit:
		bg = whiteKey
	}
	if c.Focused() == hit {
		border = forest
	}
	c.RoundedBorder(r, 5, 1, border, bg)
	c.LabelCenter(name, r, gfx.TextStyle{Size: 13, Color: fg, Weight: 550})
	c.HitWithOptions(hit, r, name, gfx.HitOptions{Role: gfx.RoleButton, Selected: active, Disabled: disabled})
	return !disabled && c.Clicked(hit)
}

func chromeIcon(c *gfx.Canvas, id int, r gfx.Rect, name string, glyph gfx.Path, cursor gfx.PointerCursor) bool {
	hit := gfx.Item(id)
	bg := parchment
	if c.Hovered() == hit {
		bg = whiteKey
	}
	c.Rounded(r, 4, bg)
	size := glyph.Size()
	icon := rect(r.X+(r.Width-size.Width)/2, r.Y+(r.Height-size.Height)/2, size.Width, size.Height)
	c.DrawPath(glyph, icon, gfx.PathStyle{Stroke: ink, StrokeWidth: 1.5})
	c.HitWithOptions(hit, r, name, gfx.HitOptions{Role: gfx.RoleButton, Cursor: cursor, SkipFocus: true})
	return c.Clicked(hit)
}

func slider(c *gfx.Canvas, id int, r gfx.Rect, name string, value float32) {
	hit := gfx.Item(id)
	shown := r
	if id == volumeSlider {
		label(c, "音量", rect(r.X, r.Y, 28, r.Height), 12, ink)
		shown = volumeControl(r)
	}
	track := sliderTrack(shown)
	c.Rounded(track, 2, rule)
	fill := track
	fill.Width *= value
	if fill.Width > 0 {
		c.Rounded(fill, 2, forest)
	}
	c.Rounded(rect(fill.X+fill.Width-4, track.Y-2, 8, 8), 4, forest)
	if c.Focused() == hit {
		c.RoundedOutline(shown, 4, 1, forest)
	}
	c.HitWithOptions(hit, shown, name, gfx.HitOptions{Role: gfx.RoleSlider, Value: fmt.Sprintf("%.0f%%", 100*value),
		Range: gfx.ValueRange{Now: float64(value), Max: 1, Step: .05, Set: true},
	})
}

func volumeControl(r gfx.Rect) gfx.Rect { return rect(r.X+33, r.Y, r.Width-33, r.Height) }

func sliderTrack(r gfx.Rect) gfx.Rect { return rect(r.X+5, r.Y+r.Height/2-2, r.Width-10, 4) }

func label(c *gfx.Canvas, text string, r gfx.Rect, size float32, col gfx.Color) {
	c.Label(text, r, gfx.TextStyle{Size: size, Color: col})
}

func fitLabel(c *gfx.Canvas, text string, r gfx.Rect, size float32, col gfx.Color) {
	if c.TextWidth(text, size) > r.Width {
		runes := []rune(text)
		n := sort.Search(len(runes)+1, func(n int) bool { return c.TextWidth(string(runes[:n])+"…", size) > r.Width })
		text = string(runes[:max(0, n-1)]) + "…"
	}
	label(c, text, r, size, col)
}

func clock(d time.Duration) string {
	d = max(d, 0)
	return fmt.Sprintf("%d:%02d", d/time.Minute, (d/time.Second)%60)
}
