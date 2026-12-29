package ignore

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestExcluded(t *testing.T) {
	tests := []struct {
		name     string
		patterns string
		path     string
		isDir    bool
		want     bool
	}{
		{"empty matcher", "", "index.html", false, false},
		{"comment and blank", "# comment\n\n", "index.html", false, false},
		{"simple glob nested", "*.log\n", "sub/a.log", false, true},
		{"simple glob root", "*.log\n", "a.log", false, true},
		{"simple glob other ext", "*.log\n", "a.txt", false, false},
		{"anchored root file", "/root.txt\n", "root.txt", false, true},
		{"anchored root file nested", "/root.txt\n", "sub/root.txt", false, false},
		{"unanchored matches nested", "root.txt\n", "sub/root.txt", false, true},
		{"dir only matches dir", "build/\n", "build", true, true},
		{"dir only excludes children", "build/\n", "build/app.js", false, true},
		{"dir only ignores file", "build/\n", "build", false, false},
		{"anchored dir root", "/dist/\n", "dist", true, true},
		{"anchored dir nested", "/dist/\n", "sub/dist", true, false},
		{"anchored glob with slash", "assets/*.tmp\n", "assets/a.tmp", false, true},
		{"anchored glob nested not matched", "assets/*.tmp\n", "assets/sub/a.tmp", false, false},
		{"anchored glob elsewhere", "assets/*.tmp\n", "other/assets/a.tmp", false, false},
		{"double star prefix", "**/temp/**\n", "temp/a", false, true},
		{"double star prefix nested", "**/temp/**\n", "x/temp/a", false, true},
		{"double star prefix dir itself", "**/temp/**\n", "temp", true, false},
		{"double star middle zero", "a/**/b\n", "a/b", false, true},
		{"double star middle one", "a/**/b\n", "a/x/b", false, true},
		{"double star middle many", "a/**/b\n", "a/x/y/b", false, true},
		{"double star middle mismatch", "a/**/b\n", "a/x/c", false, false},
		{"double star suffix", "sub/**\n", "sub/a", false, true},
		{"double star suffix nested", "sub/**\n", "sub/a/b", false, true},
		{"double star suffix dir", "sub/**\n", "sub", true, false},
		{"char class match", "file[0-9].txt\n", "file1.txt", false, true},
		{"char class no match", "file[0-9].txt\n", "filea.txt", false, false},
		{"negated char class match", "file[!0-9].txt\n", "filea.txt", false, true},
		{"negated char class no match", "file[!0-9].txt\n", "file1.txt", false, false},
		{"question mark", "a?c\n", "abc", false, true},
		{"question mark length", "a?c\n", "ac", false, false},
		{"escaped hash", `\#hash` + "\n", "#hash", false, true},
		{"escaped bang", `\!bang` + "\n", "!bang", false, true},
		{"escaped trailing space", "foo\\ \n", "foo ", false, true},
		{"trailing spaces ignored", "foo   \n", "foo", false, true},
		{"negation re-includes", "*.log\n!important.log\n", "important.log", false, false},
		{"negation other file", "*.log\n!important.log\n", "other.log", false, true},
		{"negation nested basename", "*.log\n!important.log\n", "sub/important.log", false, false},
		{"negation inside dir", "dir/*\n!dir/keep.txt\n", "dir/keep.txt", false, false},
		{"negation inside dir other", "dir/*\n!dir/keep.txt\n", "dir/other.txt", false, true},
		{"no reinclude in excluded dir", "dir/\n!dir/keep.txt\n", "dir/keep.txt", false, true},
		{"last match wins", "*.log\n!*.log\nsecret.log\n", "secret.log", false, true},
		{"last match wins reinclude", "*.log\n!*.log\nsecret.log\n", "other.log", false, false},
		{"ignore file auto excluded", "", FileName, false, true},
		{"ignore file cannot be re-included", "!" + FileName + "\n", FileName, false, true},
		{"crlf", "*.log\r\n", "a.log", false, true},
		{"leading spaces are significant", " foo\n", "foo", false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := Parse([]byte(tt.patterns))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if got := m.Excluded(tt.path, tt.isDir); got != tt.want {
				t.Errorf("Excluded(%q, %v) = %v, want %v", tt.path, tt.isDir, got, tt.want)
			}
		})
	}
}

func TestLoadMissingAndPresent(t *testing.T) {
	dir := t.TempDir()
	m, err := Load(dir)
	if err != nil {
		t.Fatalf("Load missing: %v", err)
	}
	if m.Excluded("a.log", false) {
		t.Error("empty matcher excluded a.log")
	}

	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("*.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err = Load(dir)
	if err != nil {
		t.Fatalf("Load present: %v", err)
	}
	if !m.Excluded("a.log", false) {
		t.Error("loaded matcher did not exclude a.log")
	}
}

func TestFilterFS(t *testing.T) {
	mapFS := fstest.MapFS{
		FileName:                 {Data: []byte("secret.txt\nprivate/\ndir/*.log\n!dir/keep.log\n")},
		"index.html":             {Data: []byte("index")},
		"secret.txt":             {Data: []byte("secret")},
		"private/a.txt":          {Data: []byte("a")},
		"private/sub/b.txt":      {Data: []byte("b")},
		"dir/keep.log":           {Data: []byte("keep")},
		"dir/drop.log":           {Data: []byte("drop")},
		"dir/other.txt":          {Data: []byte("other")},
		"deep/private/c.txt":     {Data: []byte("c")},
		"deep/private/ok.txt":    {Data: []byte("ok")},
		"deep/private/sub/d.t":   {Data: []byte("d")},
		"deep/other/private/e.t": {Data: []byte("e")},
	}
	m, err := Parse(mapFS[FileName].Data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	fsys := FilterFS(mapFS, m)

	for _, name := range []string{"secret.txt", "private", "private/a.txt", "private/sub/b.txt", FileName, "dir/drop.log"} {
		if _, err := fsys.Open(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Open(%q) error = %v, want fs.ErrNotExist", name, err)
		}
		if _, err := fs.Stat(fsys, name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Stat(%q) error = %v, want fs.ErrNotExist", name, err)
		}
	}

	for _, name := range []string{"index.html", "dir/keep.log", "dir/other.txt"} {
		f, err := fsys.Open(name)
		if err != nil {
			t.Errorf("Open(%q): %v", name, err)
			continue
		}
		data, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil {
			t.Errorf("ReadAll(%q): %v", name, err)
			continue
		}
		if string(data) != string(mapFS[name].Data) {
			t.Errorf("content of %q = %q, want %q", name, data, mapFS[name].Data)
		}
	}

	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		t.Fatalf("ReadDir(.): %v", err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := []string{"deep", "dir", "index.html"}
	if len(names) != len(want) {
		t.Fatalf("ReadDir(.) = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("ReadDir(.)[%d] = %q, want %q", i, names[i], want[i])
		}
	}

	entries, err = fs.ReadDir(fsys, "dir")
	if err != nil {
		t.Fatalf("ReadDir(dir): %v", err)
	}
	if len(entries) != 2 || entries[0].Name() != "keep.log" || entries[1].Name() != "other.txt" {
		names = names[:0]
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("ReadDir(dir) = %v, want [keep.log other.txt]", names)
	}

	// Exercise ReadDir with n > 0 so filtering must keep reading until it has
	// enough entries or reaches EOF.
	f, err := fsys.Open(".")
	if err != nil {
		t.Fatalf("Open(.): %v", err)
	}
	defer f.Close()
	rdf := f.(fs.ReadDirFile)
	var got []string
	for {
		batch, err := rdf.ReadDir(1)
		for _, e := range batch {
			got = append(got, e.Name())
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("ReadDir(1): %v", err)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("ReadDir(1) = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("ReadDir(1)[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestFilterFSWalkDir(t *testing.T) {
	mapFS := fstest.MapFS{
		"index.html":        {Data: []byte("index")},
		"secret.txt":        {Data: []byte("secret")},
		"private/a.txt":     {Data: []byte("a")},
		"private/sub/b.txt": {Data: []byte("b")},
	}
	m, err := Parse([]byte("secret.txt\nprivate/\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	var visited []string
	err = fs.WalkDir(FilterFS(mapFS, m), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		visited = append(visited, p)
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir: %v", err)
	}
	want := []string{".", "index.html"}
	if len(visited) != len(want) {
		t.Fatalf("visited = %v, want %v", visited, want)
	}
	for i := range want {
		if visited[i] != want[i] {
			t.Errorf("visited[%d] = %q, want %q", i, visited[i], want[i])
		}
	}
}
