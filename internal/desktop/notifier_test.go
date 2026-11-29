package desktop

import "testing"

func TestTheAppTakingNotificationsSilencesTheNodeAcrossExtensionStarts(t *testing.T) {
	dir := t.TempDir()
	on := true
	if _, _, err := storeSettings(dir, Settings{StartedName: "mac", Notify: &on}); err != nil {
		t.Fatal(err)
	}
	n := &Node{cfg: Config{Dir: dir}}
	if out, err := n.setNotifier(SetNotifierArgs{App: true}); err != nil || !out.App {
		t.Fatalf("set_notifier app: %+v %v", out, err)
	}
	// The Claude Desktop extension starts again with its notifications on.
	now, _, err := storeSettings(dir, Settings{StartedName: "mac", Notify: &on})
	if err != nil {
		t.Fatal(err)
	}
	if now.notifies() {
		t.Fatal("the node notifies per message although the app took notifications over")
	}
	if out, _ := n.setNotifier(SetNotifierArgs{App: false}); out.App {
		t.Fatal("notifications weren't given back to the node")
	}
	if s, _ := ReadSettings(dir); !s.notifies() {
		t.Fatal("given back, the node still doesn't notify")
	}
}

// TestAnExtensionPreferenceChangedDuringTakeoverHoldsWhenGivenBack: the
// extension restarts with the opposite notifications setting while the app
// owns them; giving them back applies that latest preference.
func TestAnExtensionPreferenceChangedDuringTakeoverHoldsWhenGivenBack(t *testing.T) {
	for _, first := range []bool{true, false} {
		dir := t.TempDir()
		start, flipped := first, !first
		if _, _, err := storeSettings(dir, Settings{StartedName: "mac", Notify: &start}); err != nil {
			t.Fatal(err)
		}
		n := &Node{cfg: Config{Dir: dir}}
		if _, err := n.setNotifier(SetNotifierArgs{App: true}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := storeSettings(dir, Settings{StartedName: "mac", Notify: &flipped}); err != nil {
			t.Fatal(err)
		}
		if _, err := n.setNotifier(SetNotifierArgs{App: false}); err != nil {
			t.Fatal(err)
		}
		if s, _ := ReadSettings(dir); s.notifies() != flipped {
			t.Errorf("started %t, restarted with %t during takeover: notifies %t after give-back", first, flipped, s.notifies())
		}
	}
}

// TestWhoamiSaysWhoNotifiesAndWhetherThePersonWantsIt: the app starts from
// the person's own choice, so an explicit opt-out stays off.
func TestWhoamiSaysWhoNotifiesAndWhetherThePersonWantsIt(t *testing.T) {
	dir := t.TempDir()
	off := false
	if _, _, err := storeSettings(dir, Settings{StartedName: "mac", Notify: &off}); err != nil {
		t.Fatal(err)
	}
	n := &Node{cfg: Config{Dir: dir}}
	requireNotifications(t, "opted out, node posting", n, NotificationsState{Known: true})
	if _, err := n.setNotifier(SetNotifierArgs{App: true}); err != nil {
		t.Fatal(err)
	}
	requireNotifications(t, "opted out, app posting", n, NotificationsState{Known: true, ByApp: true})
}

func requireNotifications(t *testing.T, label string, n *Node, want NotificationsState) {
	t.Helper()
	if got := n.notifications(); got != want {
		t.Fatalf("%s: %+v, want %+v", label, got, want)
	}
}
