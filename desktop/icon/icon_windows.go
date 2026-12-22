package icon

import (
	"sync"
	"syscall"
	"unsafe"

	"github.com/intrinsicgray/gossamer/desktop/icon/ico"
	"golang.org/x/sys/windows"
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	procSendMessage      = user32.NewProc("SendMessageW")
	procCreateIcon       = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon      = user32.NewProc("DestroyIcon")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
)

const (
	wmSetIcon    = 0x0080
	iconSmall    = 0
	iconBig      = 1
	lrDefaultCol = 0x00000000

	smCxIcon    = 11
	smCyIcon    = 12
	smCxSmIcon  = 49
	smCySmIcon  = 50
	iconVersion = 0x00030000
)

type windowIcons struct {
	small uintptr
	big   uintptr
}

var (
	iconsMu       sync.Mutex
	iconsByWindow = map[windows.HWND]windowIcons{}
)

func metric(index uintptr, fallback int) int {
	v, _, _ := procGetSystemMetrics.Call(index)
	if v == 0 {
		return fallback
	}
	return int(v)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func createIcon(data []byte, cx, cy int) uintptr {
	if len(data) == 0 {
		return 0
	}
	hIcon, _, _ := procCreateIcon.Call(
		uintptr(unsafe.Pointer(&data[0])),
		uintptr(len(data)),
		1, // fIcon = TRUE
		uintptr(iconVersion),
		uintptr(cx),
		uintptr(cy),
		uintptr(lrDefaultCol),
	)
	return hIcon
}

func destroyIcon(hIcon uintptr) {
	if hIcon != 0 {
		procDestroyIcon.Call(hIcon)
	}
}

func looksLikeICO(data []byte) bool {
	return len(data) >= 6 && data[0] == 0 && data[1] == 0 && data[2] == 1 && data[3] == 0
}

// payload returns the resource bytes for one icon size. For .ico files this is
// the selected directory entry's image data; other formats (for example PNG)
// are passed through unchanged.
func payload(data []byte, size int) ([]byte, bool) {
	if !looksLikeICO(data) {
		return data, true
	}
	img, err := ico.Select(data, size)
	if err != nil {
		return nil, false
	}
	return img, true
}

// Set applies the small and large icons from an .ico file to the window.
// The .ico directory is parsed and the raw image payload for each target size
// is passed to CreateIconFromResourceEx, which expects an icon image resource
// rather than the whole .ico container.
func Set(window unsafe.Pointer, data []byte) {
	if len(data) == 0 {
		return
	}
	bigW, bigH := metric(smCxIcon, 32), metric(smCyIcon, 32)
	smallW, smallH := metric(smCxSmIcon, 16), metric(smCySmIcon, 16)

	bigPayload, ok := payload(data, maxInt(bigW, bigH))
	if !ok {
		return
	}
	smallPayload, ok := payload(data, maxInt(smallW, smallH))
	if !ok {
		return
	}

	hBig := createIcon(bigPayload, bigW, bigH)
	hSmall := createIcon(smallPayload, smallW, smallH)
	if hBig == 0 && hSmall == 0 {
		return
	}

	hwnd := windows.HWND(uintptr(window))
	if hSmall != 0 {
		procSendMessage.Call(uintptr(hwnd), wmSetIcon, iconSmall, hSmall)
	}
	if hBig != 0 {
		procSendMessage.Call(uintptr(hwnd), wmSetIcon, iconBig, hBig)
	}

	iconsMu.Lock()
	old := iconsByWindow[hwnd]
	next := old
	if hSmall != 0 {
		next.small = hSmall
	}
	if hBig != 0 {
		next.big = hBig
	}
	iconsByWindow[hwnd] = next
	iconsMu.Unlock()

	// Only destroy handles previously installed by Set; the initial window
	// icon may be shared or owned by the system.
	if hSmall != 0 && old.small != 0 && old.small != hSmall {
		destroyIcon(old.small)
	}
	if hBig != 0 && old.big != 0 && old.big != hBig && old.big != old.small {
		destroyIcon(old.big)
	}
}
