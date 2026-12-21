package chat

import (
	"errors"
	"io/fs"
	"os"
	"strings"
)

// typedPath is a /file send path as it was typed or pasted.
type typedPath string

// pasted is the file a typed path names. The text exactly as typed wins;
// only when no such file exists is it read as a shell would read a pasted
// or dragged path, in quotes or with characters such as spaces escaped by
// a backslash ("Bildschirmfoto\ 2026.png"), and then only if that names a
// file. Anything else stays as typed, so the send reports it missing
// rather than choosing another file.
func (p typedPath) pasted() string {
	if !p.missing() {
		return string(p)
	}
	for _, other := range []typedPath{p.unquoted(), p.unescaped()} {
		if other != p && other.exists() {
			return string(other)
		}
	}
	return string(p)
}

func (p typedPath) exists() bool {
	_, err := os.Lstat(expandHome(string(p)))
	return err == nil
}

// missing: nothing has that name. One that can't be read is there, so
// it is sent as typed and the send says why it can't be read.
func (p typedPath) missing() bool {
	_, err := os.Lstat(expandHome(string(p)))
	return errors.Is(err, fs.ErrNotExist)
}

// unquoted is the path inside a pair of single or double quotes, or the
// path itself.
func (p typedPath) unquoted() typedPath {
	if !p.inQuotes() {
		return p
	}
	return p[1 : len(p)-1]
}

// inQuotes: the path starts and ends with the same single or double quote.
func (p typedPath) inQuotes() bool {
	return len(p) > 1 && p[0] == p[len(p)-1] && strings.IndexByte(`'"`, p[0]) >= 0
}

// shellEscaped are the characters a shell escapes in a pasted path; a
// backslash before any other character, or at the end, is kept.
const shellEscaped = " \t\\'\"()[]{}&;|<>$`!*?#~"

// unescaped drops each backslash that escapes one of those characters.
func (p typedPath) unescaped() typedPath {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p.escapes(i) {
			i++
		}
		b.WriteByte(p[i])
	}
	return typedPath(b.String())
}

// escapes: the byte at i is a backslash escaping one of those characters.
func (p typedPath) escapes(i int) bool {
	return p[i] == '\\' && i+1 < len(p) && strings.IndexByte(shellEscaped, p[i+1]) >= 0
}

// escapedSpace: the space at i is escaped by a backslash, so it belongs to
// the path, never ends it before an @agent.
func (p typedPath) escapedSpace(i int) bool {
	return i > 0 && p[i-1] == '\\'
}

// tagAt is the agent the @word after the space at i tags, when that space
// ends the path: there is one, a backslash doesn't escape it, and it isn't
// inside the quotes the rest of the line is in.
func (p typedPath) tagAt(i int) (string, bool) {
	if !p.endsPath(i) {
		return "", false
	}
	return taggedWord(string(p[i+1:]))
}

// endsPath: the space at i, if any, ends the path before an @agent: it is
// neither escaped nor inside the quotes the rest of the line is in.
func (p typedPath) endsPath(i int) bool {
	if i < 0 || p.inQuotes() {
		return false
	}
	return !p.escapedSpace(i)
}
