package fullscreen

/*
#cgo linux pkg-config: gtk+-3.0
#include <gtk/gtk.h>

void setFullscreen(void* window, int fullscreen) {
    GtkWindow* w = GTK_WINDOW(window);
    if (fullscreen) {
        gtk_window_fullscreen(w);
    } else {
        gtk_window_unfullscreen(w);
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
