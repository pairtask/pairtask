// Package pairtask embeds the reviewed collaboration skill, so installed
// clients and MCP readers use the same documents as the sandbox image.
package pairtask

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
)

//go:embed SKILL.md references/*.md
var documents embed.FS

// Files exposes only the embedded skill and its reference documents.
func Files() fs.FS { return documents }

// Read returns a bundled document, not a file on the host.
func Read(name string) ([]byte, error) { return documents.ReadFile(name) }

// Digest identifies the complete bundle, including its relative paths.
func Digest() string {
	h := sha256.New()
	_ = fs.WalkDir(documents, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := Read(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", path, len(data))
		h.Write(data)
		return nil
	})
	return fmt.Sprintf("%x", h.Sum(nil))
}
