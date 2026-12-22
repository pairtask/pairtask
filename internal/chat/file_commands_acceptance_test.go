package chat

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/filexfer"
	"github.com/pairtask/pairtask/internal/protocol"
)

type fileRecorder struct {
	list   protocol.FilesResult
	calls  []protocol.FilesRequest
	offers []filexfer.Offer
	saved  []string
	err    error
}

func (f *fileRecorder) Offer(_ context.Context, o filexfer.Offer, seal func(protocol.Message) string) (*protocol.FilesResult, error) {
	if seal == nil || seal(protocol.Message{}) != "test-seal" {
		return nil, filexfer.ErrUnsigned
	}
	f.offers = append(f.offers, o)
	return &f.list, f.err
}

func (f *fileRecorder) Save(_ context.Context, id, dest, label string) (string, *protocol.FilesResult, error) {
	f.saved = []string{id, dest, label}
	return dest, &f.list, f.err
}

func (f *fileRecorder) Do(_ context.Context, r protocol.FilesRequest) (*protocol.FilesResult, error) {
	f.calls = append(f.calls, r)
	return &f.list, f.err
}

func fileChat() (*Model, *fileRecorder) {
	m := hostedModel()
	f := &fileRecorder{}
	f.list.Incoming = []protocol.IncomingFileView{{OfferID: "abcd12345678", Contact: homeKey, Label: "script\x1b]52;bad\a", Size: 23, Exec: true, Saved: true, Released: []string{"worker"}, State: protocol.FileVerified}}
	f.list.Offered = []protocol.OfferedFileView{{OfferID: "abcd98765432", Contact: homeKey, Label: "notes.txt", From: "author", State: "pending"}}
	m.opts.Files = f
	m.opts.Seal = func(protocol.Message) string { return "test-seal" }
	m.conv.selected = contactKey(homeKey)
	return m, f
}

func runFileChat(m *Model, arg string) {
	if cmd := m.runCommand("file", argument(arg)); cmd != nil {
		m.Update(cmd())
	}
}

func TestFileChatRecipients(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	m, f := fileChat()
	for _, key := range []viewKey{{}, roomKey("studio"), m.hostedTab(homeKey, "studio")} {
		m.conv.selected = key
		runFileChat(m, "send secret")
		if len(f.offers) != 0 || m.status == "" {
			t.Fatalf("unpaired or room send %+v: %q", key, m.status)
		}
	}
	m.conv.selected = contactKey(homeKey)
	runFileChat(m, "send ~/project notes.txt @one @two")
	runFileChat(m, "send a file")
	if len(f.offers) != 2 {
		t.Fatalf("offers: %+v, status %q", f.offers, m.status)
	}
	a, b := f.offers[0], f.offers[1]
	fileChatEqual(t, "first contact", a.Contact, homeKey)
	fileChatEqual(t, "first path", a.Path, filepath.Join(home, "project notes.txt"))
	fileChatEqual(t, "agents", slices.Equal(a.To, []string{"one", "two"}), true)
	fileChatEqual(t, "second contact", b.Contact, homeKey)
	fileChatEqual(t, "person", len(b.To), 0)
	fileChatEqual(t, "second path", b.Path, "a file")
}

func fileChatEqual[T comparable](t *testing.T, field string, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("%s = %v, want %v", field, got, want)
	}
}

func TestFileChatRequiresSigningAndTransport(t *testing.T) {
	m, f := fileChat()
	m.opts.Seal = nil
	runFileChat(m, "send secret")
	if len(f.offers) != 0 || !strings.Contains(m.status, filexfer.ErrUnsigned.Error()) {
		t.Fatal(m.status)
	}
	m.opts.Files = nil
	if m.hasFiles() {
		t.Fatal("file command available with no transport")
	}
}

func TestFileChatPreservesPath(t *testing.T) {
	m, f := fileChat()
	runFileChat(m, "send two  spaces.txt @one")
	if len(f.offers) != 1 || f.offers[0].Path != "two  spaces.txt" {
		t.Errorf("different file offered: %+v", f.offers)
	}
	runFileChat(m, "save abcd1 two  spaces.txt")
	if len(f.saved) != 3 || f.saved[1] != "two  spaces.txt" {
		t.Errorf("different destination: %q", f.saved)
	}
}

func TestFileChatListAndSave(t *testing.T) {
	m, f := fileChat()
	runFileChat(m, "list")
	if m.panel == nil || m.panel.kind != "files" {
		t.Fatalf("panel: %v, %q", m.panel, m.status)
	}
	rows := strings.Join(m.fileRows(), "\n")
	for _, want := range []string{"Received", "Sent", "abcd1234", "abcd9876", "script", "23", "executable", "saved", "shared with worker", "notes.txt", "@author", "pending"} {
		if !strings.Contains(rows, want) {
			t.Errorf("missing %q in %q", want, rows)
		}
	}
	if strings.Contains(rows, "\x1b]52;") || strings.Contains(rows, "\a") {
		t.Fatalf("unsafe label: %q", rows)
	}
	runFileChat(m, "save abcd1 some folder/out")
	if !slices.Equal(f.saved, []string{"abcd12345678", "some folder/out", f.list.Incoming[0].Label}) {
		t.Fatal(f.saved)
	}
}

func TestFileChatDecisions(t *testing.T) {
	for _, tc := range []struct{ arg, op, id, agent string }{
		{"allow abcd1", protocol.FilesAccept, "abcd12345678", ""},
		{"deny abcd1", protocol.FilesReject, "abcd12345678", ""},
		{"allow abcd9", protocol.FilesApprove, "abcd98765432", ""},
		{"deny abcd9", protocol.FilesDeny, "abcd98765432", ""},
		{"share abcd1 @worker", protocol.FilesRelease, "abcd12345678", "worker"},
	} {
		m, f := fileChat()
		runFileChat(m, tc.arg)
		if len(f.calls) != 2 || f.calls[0].Op != protocol.FilesList {
			t.Fatalf("%s: %+v", tc.arg, f.calls)
		}
		r := f.calls[1]
		fileChatEqual(t, tc.arg+" operation", r.Op, tc.op)
		fileChatEqual(t, tc.arg+" offer", r.OfferID, tc.id)
		fileChatEqual(t, tc.arg+" agent", r.Agent, tc.agent)
	}
}

func TestFileChatRefusals(t *testing.T) {
	for _, arg := range []string{"allow abc", "deny abcd", "allow ffff", "save abcd notes", "save abcd9 notes", "share abcd9 @worker", "send", "save abcd1", "list extra", "share abcd1"} {
		m, f := fileChat()
		runFileChat(m, arg)
		for _, r := range f.calls {
			if r.Op != protocol.FilesList {
				t.Errorf("%s mutated %+v", arg, r)
			}
		}
		if len(f.saved)+len(f.offers) != 0 || m.status == "" {
			t.Errorf("%s: %q", arg, m.status)
		}
	}
	m, f := fileChat()
	f.err = &filexfer.BrokerError{Code: "refusal", Detail: "blocked by receiver"}
	runFileChat(m, "list")
	if m.status != "/file: blocked by receiver" {
		t.Fatal(m.status)
	}
}
