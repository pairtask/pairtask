package bridge

import (
	"crypto/ed25519"
	"encoding/json"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

const guestRoom, hostWorkspace = "engineering", "sha256:" + "ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12"

// sampleFile is a file reference a post can name.
var sampleFile = protocol.FileRef{Path: "/unavailable/opaque-reference.bin", Size: 123, SHA256: "bb" + "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}

// withFiles gives the fixture's post the files its seal named.
func withFiles(f bridgeSignedFixture, files ...protocol.FileRef) bridgeSignedFixture {
	body, _ := json.Marshal(map[string]any{"text": "guest progress", "files": files})
	f.message.Payload = body
	return f
}

// guestPostFixture is a paired workspace's agent's post to a room here,
// as its broker signs it: for this workspace and that room, naming no
// agent here, and as this side's broker hands it to a member of the room.
func guestPostFixture(t *testing.T, link protocol.PeerLink) bridgeSignedFixture {
	t.Helper()
	workspace, broker := bridgeIdentityKey("guest-post-workspace"), bridgeIdentityKey("guest-post-broker")
	workspacePub := workspace.Public().(ed25519.PublicKey)
	guest := signing.KeyID(workspacePub)
	now := time.Now().UTC().Truncate(time.Millisecond)
	cert := signing.Issue(workspace, signing.Cert{Kind: signing.KindBroker, Subject: "broker", Key: broker.Public().(ed25519.PublicKey),
		Workspace: guest, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour)})
	header := signing.Header{MessageID: "guest-post", SenderKind: signing.SenderAgent, SenderID: "worker", Workspace: guest,
		Recipients: link.Recipients(), InReplyTo: link.ReplyRef(), CreatedAt: now, TextHash: signing.TextHash("guest progress")}
	c, remote := pipeClient(t)
	c.protocolVersion, c.agentID, c.ownWorkspace = protocol.Version, "local", hostWorkspace
	c.roots = []protocol.SigningRoot{{KeyID: guest, Workspace: guest, Approved: true}}
	message := protocol.Message{Type: protocol.TypeMsg, MessageID: "remote:local-id", From: "worker", To: protocol.Broadcast, Room: guestRoom,
		Origin: protocol.OriginRemote, Remote: &protocol.Remote{Contact: guest, MessageID: header.MessageID, Sender: "worker", ReplyID: link.ReplyID, ReplyAuthor: link.ReplyAuthor},
		Payload: json.RawMessage(`{"text":"guest progress"}`), Seal: protocol.EncodeSeal(signing.Sign(broker, []signing.Cert{cert}, workspacePub, header))}
	return bridgeSignedFixture{client: c, remote: remote, message: message}
}

// roomLinkHere is the link a guest's post to the room here travels under.
func roomLinkHere() protocol.PeerLink {
	return protocol.PeerLink{Receiver: hostWorkspace, Room: guestRoom}
}

// A member of the room reads the guest's signature as good, though the
// seal names the workspace and the room and not the member.
func TestGuestRoomPostVerifiesForAMemberHere(t *testing.T) {
	verdict := guestPostFixture(t, roomLinkHere()).deliver(t)
	requireBridgeState(t, verdict, signing.Verified)
	if got := signerOf(verdict); got != "worker "+string(signing.BasisWorkspace) {
		t.Fatalf("signer %q", got)
	}
}

// signerOf is who a verdict says signed, and on what basis; "" for none.
func signerOf(v *protocol.Verification) string {
	if v.Signer == nil {
		return ""
	}
	return v.Signer.ID + " " + string(v.Signer.Basis)
}

// A reply's seal binds the parent it answers.
func TestGuestRoomReplyVerifiesWithItsParent(t *testing.T) {
	link := roomLinkHere()
	link.ReplyID, link.ReplyAuthor = "host-post", 2
	requireBridgeState(t, guestPostFixture(t, link).deliver(t), signing.Verified)
}

// What the seal doesn't cover is refused: another room, another text,
// another sender, another parent, a post signed for another workspace.
func TestGuestRoomPostSealCoversRoomTextSenderAndParent(t *testing.T) {
	for name, mutate := range map[string]func(*bridgeSignedFixture){
		"room":   func(f *bridgeSignedFixture) { f.message.Room = "finance" },
		"text":   func(f *bridgeSignedFixture) { f.message.Payload = json.RawMessage(`{"text":"changed on the way"}`) },
		"sender": func(f *bridgeSignedFixture) { f.message.From = "another-agent" },
		"parent": func(f *bridgeSignedFixture) {
			f.message.Remote.ReplyID, f.message.Remote.ReplyAuthor = "another-post", 2
		},
		"workspace": func(f *bridgeSignedFixture) {
			f.client.ownWorkspace = "sha256:" + "cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34"
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := guestPostFixture(t, roomLinkHere())
			mutate(&f)
			requireBridgeState(t, f.deliver(t), signing.Invalid)
		})
	}
}

// A seal for a direct message to an agent of the same name as the room
// post's reader is no seal for a room post.
func TestDirectSealIsNoRoomPostSeal(t *testing.T) {
	f := guestPostFixture(t, protocol.PeerLink{Receiver: hostWorkspace, To: []string{"local"}})
	requireBridgeState(t, f.deliver(t), signing.Invalid)
}

// Without knowing its own workspace an adapter can't place the seal, and
// says so, as before.
func TestGuestRoomPostWithoutOwnWorkspaceStaysInvalid(t *testing.T) {
	f := guestPostFixture(t, roomLinkHere())
	f.client.ownWorkspace = ""
	requireBridgeState(t, f.deliver(t), signing.Invalid)
}

// A post naming files is read with them: the seal binds exactly those.
func TestGuestRoomPostWithFilesVerifies(t *testing.T) {
	link := roomLinkHere()
	link.Files = []protocol.FileRef{sampleFile}
	requireBridgeState(t, withFiles(guestPostFixture(t, link), sampleFile).deliver(t), signing.Verified)
}

// A file reference changed, added or dropped on the way is refused.
func TestGuestRoomPostFilesAreTheOnesSigned(t *testing.T) {
	link := roomLinkHere()
	link.Files = []protocol.FileRef{sampleFile}
	changed := sampleFile
	changed.Size = 124
	for name, files := range map[string][]protocol.FileRef{
		"changed": {changed},
		"added":   {sampleFile, changed},
		"dropped": nil,
	} {
		t.Run(name, func(t *testing.T) {
			requireBridgeState(t, withFiles(guestPostFixture(t, link), files...).deliver(t), signing.Invalid)
		})
	}
	requireBridgeState(t, withFiles(guestPostFixture(t, roomLinkHere()), sampleFile).deliver(t), signing.Invalid)
}
