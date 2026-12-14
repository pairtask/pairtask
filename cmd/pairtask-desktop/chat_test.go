package main

import (
	"bytes"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/desktop"
)

// #629: the terminal chat on the host uses the running node's own socket
// and keys, and starts nothing itself.

func TestChatUsesTheNodesOperatorSocketAndPersonKeys(t *testing.T) {
	f, err := parseChat([]string{"--timeout", "2s", "--unsigned"}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	l := chatLaunch(f, "/data/dir")
	want := []string{desktop.OperatorSocketPath("/data/dir"), filepath.Join("/data/dir", "person")}
	if got := []string{l.Socket, l.KeysDir}; got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("socket and keys: %q, want %q", got, want)
	}
	if !l.Unsigned || l.Timeout != 2*time.Second {
		t.Fatalf("flags lost: %+v", l)
	}
	if l.SpaceAction != nil || l.Background != nil {
		t.Fatal("the host chat runs the sandbox's space commands or sync")
	}
}

func TestChatRefusesArgumentsAndBadTimeouts(t *testing.T) {
	for _, args := range [][]string{{"extra"}, {"--timeout", "0s"}, {"--timeout", "31s"}} {
		if _, err := parseChat(args, &bytes.Buffer{}); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}

func TestChatWithoutARunningNodeSaysHowToStartOne(t *testing.T) {
	dir, err := os.MkdirTemp("", "chat")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	var out, errs bytes.Buffer
	err = runChat([]string{"--dir", dir, "--timeout", "200ms"}, &out, &errs)
	if !errors.Is(err, errNoNode) || !strings.Contains(err.Error(), "open the Pairtask app") {
		t.Fatalf("no node: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("the chat created %d files in the data directory", len(entries))
	}
}

func TestOnlyAnAnsweringSocketCountsAsARunningNode(t *testing.T) {
	dir, err := os.MkdirTemp("", "chat")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	live := filepath.Join(dir, "live.sock")
	ln, err := net.Listen("unix", live)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	stale := filepath.Join(dir, "stale.sock")
	old, err := net.Listen("unix", stale)
	if err != nil {
		t.Fatal(err)
	}
	old.(*net.UnixListener).SetUnlinkOnClose(false)
	old.Close()
	if !nodeAnswers(live, time.Second) {
		t.Error("a live node reads as stopped")
	}
	if nodeAnswers(stale, time.Second) {
		t.Error("a stale socket reads as a running node")
	}
}
