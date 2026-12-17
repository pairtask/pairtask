package store

import (
	"bytes"
	"path"
	"strings"
)

// Executables (#640). Whether a file is one is judged on its first bytes
// and its label together, never on a hint from the sender: a shebang, an
// ELF, Mach-O or PE header, or a label naming an installer, a bundle or a
// script. Accepting one never runs it: a received file is kept, saved and
// opened without the exec bit.

// ExecSniffBytes is how much of a file's start the judgement reads.
const ExecSniffBytes = 8

var execMagic = [][]byte{
	[]byte("#!"),             // a script
	{0x7f, 'E', 'L', 'F'},    // ELF
	{0xfe, 0xed, 0xfa, 0xce}, // Mach-O 32
	{0xfe, 0xed, 0xfa, 0xcf}, // Mach-O 64
	{0xce, 0xfa, 0xed, 0xfe}, // Mach-O 32, little-endian
	{0xcf, 0xfa, 0xed, 0xfe}, // Mach-O 64, little-endian
	{0xca, 0xfe, 0xba, 0xbe}, // Mach-O universal (and Java classes)
	{'M', 'Z'},               // PE
}

var execSuffixes = []string{
	".app", ".pkg", ".mpkg", ".dmg", ".command", ".sh", ".bash", ".zsh", ".fish", ".csh",
	".tool", ".workflow", ".scpt", ".applescript", ".terminal", ".jar", ".exe", ".msi",
	".bat", ".cmd", ".ps1", ".vbs", ".com", ".scr", ".run", ".bin", ".appimage", ".deb", ".rpm",
}

// IsExecutable reports a file that start, its first bytes, or label make
// an executable.
func IsExecutable(start []byte, label string) bool {
	for _, m := range execMagic {
		if bytes.HasPrefix(start, m) {
			return true
		}
	}
	return execLabel(label)
}

// execLabel: a label whose last element, or any element (a bundle such as
// Foo.app/Contents/MacOS/foo), ends in an executable's suffix.
func execLabel(label string) bool {
	for _, part := range strings.Split(strings.ToLower(label), "/") {
		if part == "" {
			continue
		}
		ext := path.Ext(part)
		for _, s := range execSuffixes {
			if ext == s {
				return true
			}
		}
	}
	return false
}
