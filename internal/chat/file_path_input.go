package chat

import (
	"os"
	"strings"
)

// pasted is the path as a shell would read a pasted or dragged one: in
// quotes, or with each space and other character escaped by a backslash
// ("Bildschirmfoto\ 2026.png"). A file whose name is the text exactly
// as typed is taken as it is.
func pasted(path string) string {
	if _, err := os.Lstat(expandHome(path)); err == nil {
		return path
	}
	if quoted(path) {
		return path[1 : len(path)-1]
	}
	return unescaped(path)
}

// quoted: the path is in a pair of single or double quotes.
func quoted(path string) bool {
	if len(path) < 2 || path[0] != path[len(path)-1] {
		return false
	}
	return path[0] == '\'' || path[0] == '"'
}

// unescaped drops each backslash that escapes the character after it.
func unescaped(path string) string {
	var b strings.Builder
	escaped := false
	for _, r := range path {
		if r == '\\' && !escaped {
			escaped = true
			continue
		}
		escaped = false
		b.WriteRune(r)
	}
	return b.String()
}
