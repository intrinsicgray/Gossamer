package pack

import (
	"io"
	"io/fs"
	"path"
	"time"
)

var (
	_ fs.FS         = (*Pack)(nil)
	_ fs.ReadFileFS = (*Pack)(nil)
)

// Open implements fs.FS. Only regular asset files are exposed; paths are
// slash-separated asset names relative to the pack root. Directories are not
// listed. The returned file reads directly from the underlying pack stream
// instead of loading the whole asset into memory.
func (p *Pack) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	e, present := p.find(name)
	if !present {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	size := int64(e.Size)
	start := p.size - int64(e.Offset)
	return &packFile{
		SectionReader: io.NewSectionReader(p.at, start, size),
		name:          name,
		size:          size,
	}, nil
}

// ReadFile implements fs.ReadFileFS, reading an asset directly.
func (p *Pack) ReadFile(name string) ([]byte, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrInvalid}
	}
	data, err := p.GetAsset(name)
	if err != nil {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrNotExist}
	}
	return data, nil
}

type packFile struct {
	*io.SectionReader
	name string
	size int64
}

var (
	_ fs.File       = (*packFile)(nil)
	_ io.ReadSeeker = (*packFile)(nil)
)

func (f *packFile) Stat() (fs.FileInfo, error) {
	return packFileInfo{name: f.name, size: f.size}, nil
}

func (f *packFile) Close() error { return nil }

type packFileInfo struct {
	name string
	size int64
}

func (i packFileInfo) Name() string       { return path.Base(i.name) }
func (i packFileInfo) Size() int64        { return i.size }
func (i packFileInfo) Mode() fs.FileMode  { return 0o444 }
func (i packFileInfo) ModTime() time.Time { return time.Time{} }
func (i packFileInfo) IsDir() bool        { return false }
func (i packFileInfo) Sys() any           { return nil }
