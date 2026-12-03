package desktop

import (
	"math"
	"syscall"
	"unsafe"

	"github.com/vivaui/viva/gfx"
)

func init() {
	user32 := syscall.NewLazyDLL("user32.dll")
	getCapture := user32.NewProc("GetCapture")
	getDPI := user32.NewProc("GetDpiForWindow")
	getWindowRect := user32.NewProc("GetWindowRect")
	setWindowPos := user32.NewProc("SetWindowPos")

	type point struct{ x, y int32 }
	type bounds struct{ left, top, right, bottom int32 }

	beginNativeMove = func(press gfx.PointerEvent) func(gfx.PointerEvent) {
		// Viva captures its window on button-down before sending the pointer event.
		hwnd, _, _ := getCapture.Call()
		if hwnd == 0 {
			return nil
		}
		pixels := func(event gfx.PointerEvent) point {
			dpi, _, _ := getDPI.Call(hwnd)
			scale := float64(dpi) / 96
			return point{int32(math.Round(float64(event.ScreenX) * scale)), int32(math.Round(float64(event.ScreenY) * scale))}
		}
		var frame bounds
		if ok, _, _ := getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&frame))); ok == 0 {
			return nil
		}
		start := pixels(press)
		last := start
		return func(event gfx.PointerEvent) {
			cursor := pixels(event)
			if cursor != last {
				// Keep the grab offset in physical pixels, including across monitors.
				x, y := frame.left+cursor.x-start.x, frame.top+cursor.y-start.y
				const noSizeOrZOrderOrActivate = 0x15
				setWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), 0, 0, noSizeOrZOrderOrActivate)
				last = cursor
			}
		}
	}
}
