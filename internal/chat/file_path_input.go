package chat

import (
	"errors"
	"io/fs"
	"os"
	"strings"
)

// pasted is the file a typed path names. The text exactly as typed wins;
// only when no such file exists is it read as a shell would read a pasted
// or dragged path, in quotes or with characters such as spaces escaped by
// a backslash ("Bildschirmfoto\ 2026.png"), and then only if that names a
// file. Anything else stays as typed, so the send reports it missing
// rather than choosing another file.
func pasted(path string) string {
	if !missing(path) {
		return path
	}
	for _, other := range []string{unquoted(path), unescaped(path)} {
		if other != path && exists(other) {
			return other
		}
	}
	return path
}

func exists(path string) bool {
	_, err := os.Lstat(expandHome(path))
	return err == nil
}

// missing: nothing has that name. One that can't be read is there, so
// it is sent as typed and the send says why it can't be read.
func missing(path string) bool {
	_, err := os.Lstat(expandHome(path))
	return errors.Is(err, fs.ErrNotExist)
}

// unquoted is the path inside a pair of single or double quotes, or the
// path itself.
func unquoted(path string) string {
	if !inQuotes(path) {
		return path
	}
	return path[1 : len(path)-1]
}

// inQuotes: the path starts and ends with the same single or double quote.
func inQuotes(path string) bool {
	return len(path) > 1 && path[0] == path[len(path)-1] && strings.IndexByte(`'"`, path[0]) >= 0
}

// shellEscaped are the characters a shell escapes in a pasted path; a
// backslash before any other character, or at the end, is kept.
const shellEscaped = " \t\\'\"()[]{}&;|<>$`!*?#~"

// unescaped drops each backslash that escapes one of those characters.
func unescaped(path string) string {
	var b strings.Builder
	for i := 0; i < len(path); i++ {
		if escapes(path, i) {
			i++
		}
		b.WriteByte(path[i])
	}
	return b.String()
}

// escapes: the byte at i is a backslash escaping one of those characters.
func escapes(path string, i int) bool {
	return path[i] == '\\' && i+1 < len(path) && strings.IndexByte(shellEscaped, path[i+1]) >= 0
}

// escapedSpace: the space at i is escaped by a backslash, so it belongs to
// the path, never ends it before an @agent.
func escapedSpace(path string, i int) bool {
	return i > 0 && path[i-1] == '\\'
}

// tagAt is the agent the @word after the space at i tags, when that space
// ends the path: there is one, a backslash doesn't escape it, and it isn't
// inside the quotes the rest of the line is in.
func tagAt(path string, i int) (string, bool) {
	if !endsPath(path, i) {
		return "", false
	}
	return taggedWord(path[i+1:])
}

// endsPath: the space at i, if any, ends the path before an @agent: it is
// neither escaped nor inside the quotes the rest of the line is in.
func endsPath(path string, i int) bool {
	if i < 0 || inQuotes(path) {
		return false
	}
	return !escapedSpace(path, i)
}
