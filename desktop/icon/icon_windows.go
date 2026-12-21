package icon

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	procSendMessage = user32.NewProc("SendMessageW")
	procCreateIcon  = user32.NewProc("CreateIconFromResourceEx")
)

const (
	wmSetIcon      = 0x0080
	iconSmall      = 0
	iconBig        = 1
	lrDefaultColor = 0x00000000
)

func Set(window unsafe.Pointer, data []byte) {
	if len(data) == 0 {
		return
	}

	// An .ico file starts with a 6-byte header: reserved(2), type(2)=1, count(2).
	if len(data) < 6 {
		return
	}

	hwnd := windows.HWND(uintptr(window))
	hIcon, _, _ := procCreateIcon.Call(
		uintptr(unsafe.Pointer(&data[0])),
		uintptr(len(data)),
		1,          // fIcon = TRUE
		0x00030000, // version
		0, 0,       // desired size (0 = use actual)
		uintptr(lrDefaultColor),
	)
	if hIcon == 0 {
		return
	}

	procSendMessage.Call(uintptr(hwnd), uintptr(wmSetIcon), uintptr(iconSmall), hIcon)
	procSendMessage.Call(uintptr(hwnd), uintptr(wmSetIcon), uintptr(iconBig), hIcon)
}
