package fullscreen

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	procSetWindowLong    = user32.NewProc("SetWindowLongW")
	procSetWindowPos     = user32.NewProc("SetWindowPos")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procShowWindow       = user32.NewProc("ShowWindow")
)

// GWL_STYLE = -16. Must be passed as uintptr to Call(); use a typed var
// to avoid "constant overflows uintptr" on 32-bit targets.
var gwlStyle = uintptr(uint32(0xFFFFFFF0)) // two's complement of -16 in 32-bit

const (
	wsPopup      = uintptr(0x80000000)
	wsOverlapped = uintptr(0x00000000)
	wsVisible    = uintptr(0x10000000)
	swShow       = uintptr(5)

	hwndTop       = uintptr(0)
	swpNoZOrder   = uintptr(0x0004)
	swpFrameChang = uintptr(0x0020)
	swpShowWindow = uintptr(0x0040)

	smCxScreen = uintptr(0)
	smCyScreen = uintptr(1)
)

func Set(window unsafe.Pointer, enable bool) {
	hwnd := windows.HWND(uintptr(window))
	if enable {
		procSetWindowLong.Call(uintptr(hwnd), gwlStyle, wsPopup|wsVisible)
		cx, _, _ := procGetSystemMetrics.Call(smCxScreen)
		cy, _, _ := procGetSystemMetrics.Call(smCyScreen)
		procSetWindowPos.Call(uintptr(hwnd), hwndTop, 0, 0, cx, cy,
			swpNoZOrder|swpFrameChang|swpShowWindow)
	} else {
		procSetWindowLong.Call(uintptr(hwnd), gwlStyle, wsOverlapped|wsVisible)
		procShowWindow.Call(uintptr(hwnd), swShow)
	}
}
