// Package ignore parses a project's .gossamerignore file and decides which
// paths are excluded from serving and building.
package ignore

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// FileName is the name of the project ignore file, located in the project
// root. It is always excluded itself.
const FileName = ".gossamerignore"

// Matcher reports whether paths are excluded by a parsed .gossamerignore.
type Matcher struct {
	rules []rule
}

type rule struct {
	negated  bool
	dirOnly  bool
	anchored bool
	re       *regexp.Regexp
}

// Load reads and parses <dir>/.gossamerignore. A missing ignore file yields an
// empty matcher and no error.
func Load(dir string) (*Matcher, error) {
	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &Matcher{}, nil
		}
		return nil, fmt.Errorf("ignore: read %s: %w", FileName, err)
	}
	return Parse(data)
}

// Parse parses .gossamerignore content.
//
// Syntax follows .gitignore conventions:
//   - blank lines and lines starting with '#' are ignored;
//   - '!' prefix negates a pattern (the last matching rule wins);
//   - a trailing '/' matches directories only;
//   - a leading or embedded '/' anchors the pattern to the project root;
//     otherwise the pattern matches a single path component at any depth;
//   - '*' and '?' match within one path component, '**' crosses directories;
//   - '[...]' matches a character class, and '\' escapes the next character.
//
// As in .gitignore, a file inside an excluded directory cannot be re-included.
func Parse(data []byte) (*Matcher, error) {
	m := &Matcher{}
	text := strings.TrimPrefix(string(data), "\ufeff")
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		line = trimTrailingSpaces(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		r := rule{}
		if strings.HasPrefix(line, "!") {
			r.negated = true
			line = line[1:]
		}
		if line == "" {
			continue
		}
		if endsWithUnescapedSlash(line) {
			r.dirOnly = true
			line = line[:len(line)-1]
		}
		if strings.HasPrefix(line, "/") {
			r.anchored = true
			line = line[1:]
		}
		if line == "" {
			continue
		}
		if strings.Contains(line, "/") {
			r.anchored = true
		}

		expr, err := globToRegexp(line)
		if err != nil {
			return nil, fmt.Errorf("ignore: invalid pattern %q: %w", line, err)
		}
		re, err := regexp.Compile(expr)
		if err != nil {
			return nil, fmt.Errorf("ignore: invalid pattern %q: %w", line, err)
		}
		r.re = re
		m.rules = append(m.rules, r)
	}
	return m, nil
}

// trimTrailingSpaces removes trailing spaces that are not escaped with a
// backslash, matching .gitignore behaviour.
func trimTrailingSpaces(s string) string {
	end := len(s)
	for end > 0 && s[end-1] == ' ' {
		backslashes := 0
		for i := end - 2; i >= 0 && s[i] == '\\'; i-- {
			backslashes++
		}
		if backslashes%2 == 1 {
			break
		}
		end--
	}
	return s[:end]
}

func endsWithUnescapedSlash(s string) bool {
	if !strings.HasSuffix(s, "/") {
		return false
	}
	backslashes := 0
	for i := len(s) - 2; i >= 0 && s[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 0
}

// globToRegexp translates a gitignore glob into an anchored regular
// expression. Slash-separated paths are expected.
func globToRegexp(pattern string) (string, error) {
	var b strings.Builder
	b.WriteByte('^')

	for i := 0; i < len(pattern); {
		c := pattern[i]
		switch c {
		case '\\':
			if i+1 < len(pattern) {
				b.WriteString(regexp.QuoteMeta(string(pattern[i+1])))
				i += 2
			} else {
				b.WriteString(`\\`)
				i++
			}
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				prevIsSlashOrStart := i == 0 || pattern[i-1] == '/'
				if i+2 < len(pattern) && pattern[i+2] == '/' && prevIsSlashOrStart {
					b.WriteString("(?:.*/)?")
					i += 3
					continue
				}
				if i+2 == len(pattern) && prevIsSlashOrStart {
					b.WriteString(".*")
					i += 2
					continue
				}
				// Consecutive asterisks without directory semantics behave
				// like a single '*'.
				b.WriteString("[^/]*")
				for i < len(pattern) && pattern[i] == '*' {
					i++
				}
				continue
			}
			b.WriteString("[^/]*")
			i++
		case '?':
			b.WriteString("[^/]")
			i++
		case '[':
			class, next, ok := translateClass(pattern, i)
			if !ok {
				b.WriteString(`\[`)
				i++
				continue
			}
			b.WriteString(class)
			i = next
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
			i++
		}
	}

	b.WriteByte('$')
	return b.String(), nil
}

// translateClass translates a [...] character class starting at pattern[start]
// (which must be '['). It returns the regexp fragment, the index after the
// closing ']' and whether a valid class was found.
func translateClass(pattern string, start int) (string, int, bool) {
	i := start + 1
	negated := false
	if i < len(pattern) && (pattern[i] == '!' || pattern[i] == '^') {
		negated = true
		i++
	}
	bodyStart := i
	if i < len(pattern) && pattern[i] == ']' {
		// A closing bracket immediately after '[' or '[!' is literal.
		i++
	}
	for i < len(pattern) && pattern[i] != ']' {
		if pattern[i] == '\\' && i+1 < len(pattern) {
			i += 2
			continue
		}
		i++
	}
	if i >= len(pattern) {
		return "", 0, false
	}
	content := pattern[bodyStart:i]
	if content == "" {
		return "", 0, false
	}

	var b strings.Builder
	b.WriteByte('[')
	if negated {
		b.WriteByte('^')
	}
	for k := 0; k < len(content); k++ {
		ch := content[k]
		if ch == '\\' && k+1 < len(content) {
			k++
			ch = content[k]
		}
		switch ch {
		case '\\', ']', '[', '^':
			b.WriteByte('\\')
		}
		b.WriteByte(ch)
	}
	b.WriteByte(']')
	return b.String(), i + 1, true
}

// Excluded reports whether rel, a slash-separated path relative to the project
// root, is excluded. isDir must reflect whether rel is a directory.
//
// If a parent directory is excluded, every path beneath it is excluded too,
// even when a later '!' pattern would otherwise match the child.
func (m *Matcher) Excluded(rel string, isDir bool) bool {
	if m == nil {
		return rel == FileName
	}
	clean := path.Clean(rel)
	if clean == "." {
		return false
	}
	clean = strings.TrimPrefix(clean, "/")
	if clean == FileName {
		return true
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}

	for i := 0; i < len(clean); i++ {
		if clean[i] == '/' && m.excludedSelf(clean[:i], true) {
			return true
		}
	}
	return m.excludedSelf(clean, isDir)
}

// excludedSelf evaluates the rules against rel itself, ignoring whether an
// ancestor directory is excluded.
func (m *Matcher) excludedSelf(rel string, isDir bool) bool {
	excluded := false
	base := path.Base(rel)
	for _, r := range m.rules {
		if r.dirOnly && !isDir {
			continue
		}
		target := rel
		if !r.anchored {
			target = base
		}
		if r.re.MatchString(target) {
			excluded = !r.negated
		}
	}
	return excluded
}

// FilterFS returns an fs.FS that hides paths excluded by m. Opening or stating
// an excluded path reports fs.ErrNotExist, and directory listings omit
// excluded entries.
func FilterFS(fsys fs.FS, m *Matcher) fs.FS {
	if fsys == nil {
		panic("ignore: nil fs.FS")
	}
	if m == nil {
		m = &Matcher{}
	}
	return filteredFS{fsys: fsys, m: m}
}

type filteredFS struct {
	fsys fs.FS
	m    *Matcher
}

func (f filteredFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	file, err := f.fsys.Open(name)
	if err != nil {
		return nil, err
	}
	if name == "." {
		return &filteredFile{File: file, name: name, m: f.m}, nil
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if f.m.Excluded(name, info.IsDir()) {
		_ = file.Close()
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	if info.IsDir() {
		return &filteredFile{File: file, name: name, m: f.m}, nil
	}
	return file, nil
}

type filteredFile struct {
	fs.File
	name string
	m    *Matcher
}

func (f *filteredFile) ReadDir(n int) ([]fs.DirEntry, error) {
	rdf, ok := f.File.(fs.ReadDirFile)
	if !ok {
		return nil, &fs.PathError{Op: "readdir", Path: f.name, Err: fs.ErrInvalid}
	}
	var out []fs.DirEntry
	for {
		want := -1
		if n > 0 {
			want = n - len(out)
		}
		entries, err := rdf.ReadDir(want)
		for _, entry := range entries {
			child := path.Join(f.name, entry.Name())
			if !f.m.Excluded(child, entry.IsDir()) {
				out = append(out, entry)
			}
		}
		if n > 0 && len(out) >= n {
			return out, nil
		}
		if err != nil {
			if errors.Is(err, io.EOF) && (n <= 0 || len(out) > 0) {
				return out, nil
			}
			return out, err
		}
		if n <= 0 {
			return out, nil
		}
	}
}
