package fullscreen

import (
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	procGetWindowLongPtr = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtr = user32.NewProc("SetWindowLongPtrW")
	procSetWindowPos     = user32.NewProc("SetWindowPos")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procShowWindow       = user32.NewProc("ShowWindow")
)

// GWL_STYLE = -16. Must be passed as uintptr to Call(); use a typed var
// to avoid "constant overflows uintptr" on 32-bit targets.
var gwlStyle = uintptr(uint32(0xFFFFFFF0)) // two's complement of -16 in 32-bit

const (
	wsPopup            = uintptr(0x80000000)
	wsOverlappedWindow = uintptr(0x00CF0000)
	wsVisible          = uintptr(0x10000000)
	swShow             = uintptr(5)

	hwndTop       = uintptr(0)
	swpNoSize     = uintptr(0x0001)
	swpNoMove     = uintptr(0x0002)
	swpNoZOrder   = uintptr(0x0004)
	swpNoActivate = uintptr(0x0010)
	swpFrameChang = uintptr(0x0020)
	swpShowWindow = uintptr(0x0040)

	smCxScreen = uintptr(0)
	smCyScreen = uintptr(1)
)

var (
	styleMu       sync.Mutex
	originalStyle = map[windows.HWND]uintptr{}
)

func windowStyle(hwnd windows.HWND) uintptr {
	style, _, _ := procGetWindowLongPtr.Call(uintptr(hwnd), gwlStyle)
	return style
}

func setWindowStyle(hwnd windows.HWND, style uintptr) {
	procSetWindowLongPtr.Call(uintptr(hwnd), gwlStyle, style)
}

func Set(window unsafe.Pointer, enable bool) {
	hwnd := windows.HWND(uintptr(window))
	if enable {
		styleMu.Lock()
		style, ok := originalStyle[hwnd]
		if !ok {
			style = windowStyle(hwnd)
			originalStyle[hwnd] = style
		}
		styleMu.Unlock()

		// Keep the saved style for leaving fullscreen; only switch the live
		// window to a borderless, visible popup covering the screen.
		setWindowStyle(hwnd, wsPopup|wsVisible)
		cx, _, _ := procGetSystemMetrics.Call(smCxScreen)
		cy, _, _ := procGetSystemMetrics.Call(smCyScreen)
		procSetWindowPos.Call(uintptr(hwnd), hwndTop, 0, 0, cx, cy,
			swpNoZOrder|swpFrameChang|swpShowWindow)
	} else {
		styleMu.Lock()
		style, ok := originalStyle[hwnd]
		if ok {
			delete(originalStyle, hwnd)
		}
		styleMu.Unlock()
		if !ok {
			style = wsOverlappedWindow | wsVisible
		}

		setWindowStyle(hwnd, style)
		procSetWindowPos.Call(uintptr(hwnd), hwndTop, 0, 0, 0, 0,
			swpNoZOrder|swpNoSize|swpNoMove|swpNoActivate|swpFrameChang)
		procShowWindow.Call(uintptr(hwnd), swShow)
	}
}
