package desktop

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSettingsGivenTogetherAreAllKept(t *testing.T) {
	for i := range 20 {
		dir := t.TempDir()
		var wg sync.WaitGroup
		start := make(chan struct{})
		for _, given := range []Settings{{Name: "Box"}, {Pairbook: "https://book.example"}, {Address: "box:7445"}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if _, _, err := storeSettings(dir, given); err != nil {
					t.Error(err)
				}
			}()
		}
		close(start)
		wg.Wait()
		s, err := ReadSettings(dir)
		if err != nil {
			t.Fatal(err)
		}
		if want := (Settings{Name: "Box", Pairbook: "https://book.example", Address: "box:7445"}); !sameSettings(s, want) {
			t.Fatalf("round %d kept %+v", i, s)
		}
	}
}

func TestARunningCopyUsesTheLatestPairbook(t *testing.T) {
	dir, err := os.MkdirTemp("", "pt-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ctx := context.Background()
	first, err := Start(ctx, Config{Dir: dir, Pairbook: "https://old.example"})
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := Start(ctx, Config{Dir: dir, Pairbook: "https://new.example"})
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	r, err := first.pairbookJoin(ctx, PairbookJoinArgs{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Guidance, "new.example") {
		t.Fatalf("the copy started first still points at its own Pairbook: %s", r.Guidance)
	}
}

func TestSetNameIsKeptAndChecked(t *testing.T) {
	n := &Node{cfg: Config{Dir: t.TempDir()}}
	if _, err := n.setName(SetNameArgs{Name: "  Siamion's Mac  "}); err != nil {
		t.Fatal(err)
	}
	s, err := ReadSettings(n.cfg.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "Siamion's Mac" {
		t.Fatalf("stored name %q", s.Name)
	}
	for _, bad := range []string{"", "   ", strings.Repeat("x", 65), "two\nlines"} {
		if _, err := n.setName(SetNameArgs{Name: bad}); err == nil {
			t.Fatalf("name %q was accepted", bad)
		}
	}
	if s, _ := ReadSettings(n.cfg.Dir); s.Name != "Siamion's Mac" {
		t.Fatalf("a refused name changed the stored one to %q", s.Name)
	}
}

func TestAConnectingClientIsNoted(t *testing.T) {
	n := &Node{cfg: Config{Dir: t.TempDir()}}
	n.noteClient("claude-code")
	seen, err := ReadSeenClients(n.cfg.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if at, ok := seen["claude-code"]; !ok || time.Since(at) > time.Minute {
		t.Fatalf("seen %v", seen)
	}
}

func TestTheOffSwitchIsKept(t *testing.T) {
	dir := t.TempDir()
	n := &Node{cfg: Config{Dir: dir}}
	wantOff(t, n, false)
	keep(t, dir, Settings{Paused: ptr(true)})
	wantOff(t, n, true)
	// Another setting given later keeps the switch, as a restart does.
	keep(t, dir, Settings{Name: "Mac"})
	wantOff(t, n, true)
	if s, _ := ReadSettings(dir); sameSettings(s, Settings{Name: "Mac"}) {
		t.Fatal("settings that differ only by the switch compare equal")
	}
	keep(t, dir, Settings{Paused: ptr(false)})
	wantOff(t, n, false)
}

func keep(t *testing.T, dir string, s Settings) {
	t.Helper()
	if _, _, err := storeSettings(dir, s); err != nil {
		t.Fatal(err)
	}
}

func ptr(b bool) *bool { return &b }

func wantOff(t *testing.T, n *Node, off bool) {
	t.Helper()
	if n.pausedSetting() != off {
		t.Fatalf("stored switch is %v, want %v", !off, off)
	}
}

func TestAnInboxReadWhileOffDoesntWait(t *testing.T) {
	dir := t.TempDir()
	keep(t, dir, Settings{Paused: ptr(true)})
	n := &Node{cfg: Config{Dir: dir}}
	if p := n.requestSync(context.Background(), "sha256:peer"); p.refused != pausedReason {
		t.Fatalf("a read while off asked for a session: %+v", p)
	}
}
