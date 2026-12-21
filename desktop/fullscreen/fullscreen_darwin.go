package fullscreen

/*
#cgo darwin CFLAGS: -x objective-c
#cgo darwin LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

void setFullscreen(void* window, int fullscreen) {
    NSWindow* w = (__bridge NSWindow*)window;
    BOOL isFullscreen = (w.styleMask & NSWindowStyleMaskFullScreen) != 0;
    if (fullscreen && !isFullscreen) {
        [w toggleFullScreen:nil];
    } else if (!fullscreen && isFullscreen) {
        [w toggleFullScreen:nil];
    }
}
*/
import "C"
import "unsafe"

func Set(window unsafe.Pointer, enable bool) {
	if enable {
		C.setFullscreen(window, 1)
	} else {
		C.setFullscreen(window, 0)
	}
}
