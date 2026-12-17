package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// An agent's upload (#640): its adapter sends a file's bytes in order,
// staged here under the agent's own name, and then offers it. The broker
// never opens a path the agent names.

const (
	stagingDir = "staging"
	// UploadRetention is how long a staged upload not offered is kept.
	UploadRetention = time.Hour
)

// ErrUploadOffset is bytes that don't continue an upload where it ends.
var ErrUploadOffset = errors.New("files: an upload continues where it ends")

// ErrUnknownUpload is an upload this agent has not staged.
var ErrUnknownUpload = errors.New("files: no such upload of this agent")

// stagedPath is agent's upload id: under a name only that agent's
// uploads take.
func (p *PeerMessages) stagedPath(agent, upload string) (string, error) {
	if !messaging.ValidAgent(agent) || !validUploadID(upload) {
		return "", fmt.Errorf("%w: upload", messaging.ErrInvalid)
	}
	dir, err := p.filesDir(stagingDir)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(agent))
	return filepath.Join(dir, hex.EncodeToString(sum[:8])+"-"+upload), nil
}

func validUploadID(id string) bool { return messaging.ValidOfferID(id) }

// StageUpload appends data to agent's upload at offset, its size so far,
// and returns the new size. An upload starts at offset 0 and holds at most
// MaxFileBytes.
func (p *PeerMessages) StageUpload(agent, upload string, offset int64, data []byte) (int64, error) {
	path, err := p.stagedPath(agent, upload)
	if err != nil {
		return 0, err
	}
	flags := os.O_WRONLY | syscall.O_NOFOLLOW
	if offset == 0 {
		flags |= os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if errors.Is(err, os.ErrNotExist) {
		return 0, ErrUploadOffset
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if info.Size() != offset {
		return info.Size(), ErrUploadOffset
	}
	if offset+int64(len(data)) > messaging.MaxFileBytes {
		return offset, ErrFileTooLarge
	}
	if _, err := f.WriteAt(data, offset); err != nil {
		return offset, err
	}
	return offset + int64(len(data)), nil
}

// OfferUpload offers agent's staged upload as req, which names no content
// of its own; the upload is gone after, offered or not.
func (p *PeerMessages) OfferUpload(ctx context.Context, upload string, req OfferFile) (OfferedFile, error) {
	path, err := p.stagedPath(req.From, upload)
	if err != nil {
		return OfferedFile{}, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) {
		return OfferedFile{}, ErrUnknownUpload
	}
	if err != nil {
		return OfferedFile{}, err
	}
	defer os.Remove(path)
	defer f.Close()
	req.Content = f
	return p.OfferFile(ctx, req)
}

// expireUploads removes uploads staged longer than UploadRetention ago.
func (p *PeerMessages) expireUploads(now time.Time) error {
	if p.files == "" {
		return nil
	}
	dir := filepath.Join(p.files, stagingDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && now.Sub(info.ModTime()) > UploadRetention {
			err = os.Remove(filepath.Join(dir, e.Name()))
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// AgentFiles are the files agent may read, verified and released to it or
// intended for it under verify access, and the files it offered.
func (p *PeerMessages) AgentFiles(ctx context.Context, agent string, now time.Time) ([]IncomingFile, []OfferedFile, error) {
	s, err := p.FileSettings(ctx)
	if err != nil {
		return nil, nil, err
	}
	in, err := p.IncomingFiles(ctx, "", now)
	if err != nil {
		return nil, nil, err
	}
	out, err := p.OfferedFiles(ctx, "", now)
	if err != nil {
		return nil, nil, err
	}
	readable := slices.DeleteFunc(in, func(f IncomingFile) bool {
		return f.State != IncomingVerified || !(slices.Contains(f.Released, agent) || s.AgentAccess == AccessVerify && slices.Contains(f.To, agent))
	})
	own := slices.DeleteFunc(out, func(f OfferedFile) bool { return f.From != agent })
	return readable, own, nil
}
