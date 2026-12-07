package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	skill "github.com/pairtask/pairtask/docs/skills/pairtask"
)

func (e clientEnv) skillRoot() string {
	return filepath.Join(e.dir, "skill-bundles", "pairtask")
}

func (e clientEnv) skillTarget() string {
	return filepath.Join(e.skillRoot(), skill.Digest())
}

// verifySkillBundle checks every embedded document byte-for-byte. Refuse
// missing or changed files and symlinked directories rather than silently
// treating a different bundle as installed.
func verifySkillBundle(dir string) error {
	return fs.WalkDir(skill.Files(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return verifySkillEntry(dir, path, entry)
	})
}

func verifySkillEntry(dir, path string, entry fs.DirEntry) error {
	at := filepath.Join(dir, path)
	info, err := os.Lstat(at)
	if err != nil {
		return err
	}
	if info.IsDir() && entry.IsDir() {
		return nil
	}
	if entry.IsDir() || !info.Mode().IsRegular() {
		return fmt.Errorf("unexpected skill bundle entry: %s", path)
	}
	return verifySkillFile(at, path)
}

func verifySkillFile(at, path string) error {
	want, err := skill.Read(path)
	if err != nil {
		return err
	}
	got, err := os.ReadFile(at)
	if err != nil || !bytes.Equal(got, want) {
		return fmt.Errorf("changed skill bundle file: %s", path)
	}
	return nil
}

// stageSkillBundle publishes a complete immutable directory before any
// discovery link points at it. Old versions stay intact for open sessions.
func (e clientEnv) stageSkillBundle() error {
	target := e.skillTarget()
	if _, err := os.Lstat(target); err == nil {
		return verifySkillBundle(target)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return publishSkillBundle(e.skillRoot(), target)
}

func publishSkillBundle(root, target string) error {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(root, ".stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := copySkillBundle(stage); err != nil {
		return err
	}
	return os.Rename(stage, target)
}

func copySkillBundle(dir string) error {
	return fs.WalkDir(skill.Files(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := filepath.Join(dir, path)
		if entry.IsDir() {
			return os.MkdirAll(to, 0o700)
		}
		data, err := skill.Read(path)
		if err != nil {
			return err
		}
		return os.WriteFile(to, data, 0o600)
	})
}
