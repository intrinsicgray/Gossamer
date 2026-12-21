package icon

import "unsafe"

// Set is a no-op on macOS.
// The application icon must be set at build time inside the .app bundle
// via Info.plist (CFBundleIconFile) and a proper .icns file.
func Set(_ unsafe.Pointer, _ []byte) {}
