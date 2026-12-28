package chat_test

import (
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

// usedCapabilities is every capability the chat checks with HasCapability,
// by its constant's name.
var usedCapabilities = map[string]string{
	"CapabilityAskFindings":         protocol.CapabilityAskFindings,
	"CapabilityAssignments":         protocol.CapabilityAssignments,
	"CapabilityConsentPrompts":      protocol.CapabilityConsentPrompts,
	"CapabilityContactAddress":      protocol.CapabilityContactAddress,
	"CapabilityContactBlock":        protocol.CapabilityContactBlock,
	"CapabilityContactFind":         protocol.CapabilityContactFind,
	"CapabilityContactMessages":     protocol.CapabilityContactMessages,
	"CapabilityContactNames":        protocol.CapabilityContactNames,
	"CapabilityContactPause":        protocol.CapabilityContactPause,
	"CapabilityContactReviews":      protocol.CapabilityContactReviews,
	"CapabilityContactRouting":      protocol.CapabilityContactRouting,
	"CapabilityContactEveryone":     protocol.CapabilityContactEveryone,
	"CapabilityContactShareSync":    protocol.CapabilityContactShareSync,
	"CapabilityContactUnpair":       protocol.CapabilityContactUnpair,
	"CapabilityMentions":            protocol.CapabilityMentions,
	"CapabilityPairedMentions":      protocol.CapabilityPairedMentions,
	"CapabilityPairing":             protocol.CapabilityPairing,
	"CapabilityPairingContacts":     protocol.CapabilityPairingContacts,
	"CapabilityPairingDiscoverable": protocol.CapabilityPairingDiscoverable,
	"CapabilityPairingRedeem":       protocol.CapabilityPairingRedeem,
	"CapabilityPairingRepair":       protocol.CapabilityPairingRepair,
	"CapabilityReviewAdvisories":    protocol.CapabilityReviewAdvisories,
	"CapabilityReviewAskRefs":       protocol.CapabilityReviewAskRefs,
	"CapabilityReviewFailures":      protocol.CapabilityReviewFailures,
	"CapabilityReviews":             protocol.CapabilityReviews,
	"CapabilityReviewSupersede":     protocol.CapabilityReviewSupersede,
	"CapabilityRoomAcks":            protocol.CapabilityRoomAcks,
	"CapabilityRoomsWaiting":        protocol.CapabilityRoomsWaiting,
	"CapabilitySpaceTabs":           protocol.CapabilitySpaceTabs,
	"CapabilityStats":               protocol.CapabilityStats,
	"CapabilityUpdateNotice":        protocol.CapabilityUpdateNotice}

// The broker offers a capability only to a session opened at the version
// that brought it. The chat opened at 26 while space tabs need 33, so the
// real chat never showed a space tab: tests that hand the model its
// capabilities can't see that (Siamion, 2026-12-08).
func TestSessionVersionOffersEveryCapabilityUsed(t *testing.T) {
	offered := protocol.SessionCapabilitiesFor(chat.SessionVersion)
	for name, capability := range usedCapabilities {
		if !slices.Contains(offered, capability) {
			t.Errorf("the chat uses %s, but a session at version %d isn't offered it", name, chat.SessionVersion)
		}
	}
}

// Every HasCapability in the chat's code is in usedCapabilities, so a new
// one is checked above too.
func TestUsedCapabilitiesListsEveryCheck(t *testing.T) {
	var missing []string
	for _, name := range capabilitiesChecked(t) {
		if _, ok := usedCapabilities[name]; !ok && !slices.Contains(missing, name) {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("add these to usedCapabilities: %v", missing)
	}
}

var (
	capabilityCheck = regexp.MustCompile(`HasCapability\(protocol\.(Capability[A-Za-z]+)\)`)
	chatSource      = regexp.MustCompile(`^[a-z_]+\.go$`)
)

// capabilitiesChecked are the capability names HasCapability is called
// with in the chat's own (non-test) source.
func capabilitiesChecked(t *testing.T) []string {
	t.Helper()
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		if !chatSource.MatchString(f.Name()) || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		src, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range capabilityCheck.FindAllStringSubmatch(string(src), -1) {
			names = append(names, m[1])
		}
	}
	return names
}
