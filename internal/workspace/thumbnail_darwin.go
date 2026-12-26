//go:build darwin && cgo

package workspace

/*
#cgo LDFLAGS: -framework ImageIO -framework CoreFoundation -framework CoreGraphics -framework Foundation
#include <CoreFoundation/CoreFoundation.h>
CFDataRef tkThumbnail(const void *, long, int);
*/
import "C"

import "unsafe"

// The source bytes are borrowed only for the synchronous ImageIO call.
// Copy the encoded preview out before releasing the retained CFData.
func nativeThumbnail(data []byte, edge int) (Image, bool) {
	if len(data) == 0 {
		return Image{}, false
	}
	out := C.tkThumbnail(unsafe.Pointer(&data[0]), C.long(len(data)), C.int(edge))
	if out == 0 {
		return Image{}, false
	}
	defer C.CFRelease(C.CFTypeRef(out))
	n := C.CFDataGetLength(out)
	if n <= 0 || n > maxImage {
		return Image{}, false
	}
	im, err := raster(C.GoBytes(unsafe.Pointer(C.CFDataGetBytePtr(out)), C.int(n)))
	return im, err == nil
}
