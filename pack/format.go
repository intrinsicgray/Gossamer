// Package pack implements reading and writing of the resource pack.
//
// On-disk layout (little-endian):
//
// [Header 16B][TOC N*36B][Blob_0]...[Blob_N-1][Footer 12B]
//
// Every offset is negative from EOF, so a pack can be appended to an
// executable or placed in a sidecar file without changing its bytes.
// TOC entries identify assets by the SHA-1 hash of their slash-separated path.
package pack

import (
	"encoding/binary"
	"io"
	"sync"
)

const (
	MagicHeader = "RESH"
	MagicFooter = "RESF"
	Version     = uint8(1)

	HeaderSize   = int64(16)
	TOCEntrySize = int64(36)
	FooterSize   = int64(12)
)

// Extension is the conventional file extension of resource packs.
const Extension = ".gsres"

var Endian = binary.LittleEndian

// Header is 16 bytes, little-endian.
type Header struct {
	Magic      [4]byte
	Version    uint8
	Flags      uint8
	NumEntries uint16
	TOCOffset  uint64 // negative offset from EOF
}

// TOCEntry is 36 bytes, little-endian.
type TOCEntry struct {
	Hash   [20]byte // SHA-1 of the asset path
	Offset uint64   // negative offset from EOF
	Size   uint64
}

// Footer is 12 bytes, little-endian.
type Footer struct {
	Magic        [4]byte
	HeaderOffset uint64 // negative offset from EOF
}

type Pack struct {
	Header  Header
	Entries []TOCEntry
	Footer  Footer

	index  map[[20]byte]int
	reader io.ReadSeeker
	closer io.Closer
	mutex  sync.Mutex
}
