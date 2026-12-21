package icon

/*
#cgo linux pkg-config: gtk+-3.0
#include <gtk/gtk.h>

void setIconFromBytes(void* window, const guchar* data, gsize length) {
    GtkWindow* w = GTK_WINDOW(window);
    GdkPixbufLoader* loader = gdk_pixbuf_loader_new();
    GError* err = NULL;
    if (gdk_pixbuf_loader_write(loader, data, length, &err) && err == NULL) {
        gdk_pixbuf_loader_close(loader, NULL);
        GdkPixbuf* pixbuf = gdk_pixbuf_loader_get_pixbuf(loader);
        if (pixbuf != NULL) {
            gtk_window_set_icon(w, pixbuf);
        }
    }
    g_object_unref(loader);
}
*/
import "C"
import (
	"unsafe"
)

func Set(window unsafe.Pointer, data []byte) {
	if len(data) == 0 {
		return
	}
	C.setIconFromBytes(
		window,
		(*C.guchar)(unsafe.Pointer(&data[0])),
		C.gsize(len(data)),
	)
}
