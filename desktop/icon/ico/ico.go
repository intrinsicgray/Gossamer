// Package ico parses Windows .ico files and selects image payloads for
// CreateIconFromResourceEx. It has no platform-specific dependencies so it can
// be tested on any OS.
package ico

import (
	"encoding/binary"
	"errors"
	"fmt"
)

type image struct {
	width, height int
	offset, size  int
}

// Select returns the raw image data from an .ico file whose dimensions best
// match size pixels. The returned slice aliases data and must not be modified.
func Select(data []byte, size int) ([]byte, error) {
	if len(data) < 6 {
		return nil, errors.New("ico: truncated header")
	}
	reserved := binary.LittleEndian.Uint16(data[0:2])
	typ := binary.LittleEndian.Uint16(data[2:4])
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if reserved != 0 || typ != 1 {
		return nil, errors.New("ico: not an icon file")
	}
	if count == 0 {
		return nil, errors.New("ico: no images")
	}
	if len(data) < 6+16*count {
		return nil, errors.New("ico: truncated directory")
	}

	images := make([]image, 0, count)
	for i := 0; i < count; i++ {
		entry := data[6+16*i : 6+16*(i+1)]
		w := int(entry[0])
		h := int(entry[1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		sizeBytes := int(binary.LittleEndian.Uint32(entry[8:12]))
		offset := int(binary.LittleEndian.Uint32(entry[12:16]))
		if sizeBytes <= 0 || offset < 0 || offset > len(data) || sizeBytes > len(data)-offset {
			return nil, fmt.Errorf("ico: image %d is out of bounds", i)
		}
		images = append(images, image{
			width:  w,
			height: h,
			offset: offset,
			size:   sizeBytes,
		})
	}

	if size <= 0 {
		size = 32
	}
	best := -1
	bestLarger := false
	for i, img := range images {
		dim := img.width
		if img.height > dim {
			dim = img.height
		}
		if dim == size {
			best = i
			break
		}
		larger := dim > size
		if best == -1 {
			best = i
			bestLarger = larger
			continue
		}
		bestDim := images[best].width
		if images[best].height > bestDim {
			bestDim = images[best].height
		}
		switch {
		case larger && !bestLarger:
			best = i
			bestLarger = true
		case larger && bestLarger:
			if dim < bestDim {
				best = i
			}
		case !larger && !bestLarger:
			if dim > bestDim {
				best = i
			}
		}
	}

	img := images[best]
	return data[img.offset : img.offset+img.size], nil
}
