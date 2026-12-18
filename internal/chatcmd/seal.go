package chatcmd

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"time"

	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

// Sealing (#115): the operator's own clients sign each message with a
// device key this account's person key certified. The person key is
// registered with the broker over the operator socket, the operator's
// approval of it; no agent and no broker can then speak as the operator.

// Sealer loads the keys in dir, registers their person key with the
// broker on socket (the operator's own approval of it) and returns what
// seals an operator message for that workspace. With no keys in dir it is
// personkey.ErrNoKeys; any other failure means the operator's messages
// can't be signed.
func Sealer(ctx context.Context, socket, dir string) (func(protocol.Message) string, error) {
	keys, err := personkey.Load(dir)
	if err != nil {
		return nil, err
	}
	return registerSealer(ctx, socket, keys)
}

// registerSealer registers exactly these keys' person key with the broker
// and returns what seals with them: what a caller checked is what is
// registered and signs.
func registerSealer(ctx context.Context, socket string, keys *personkey.Keys) (func(protocol.Message) string, error) {
	view, err := RegisterPerson(ctx, socket, keys)
	if err != nil {
		return nil, err
	}
	return func(msg protocol.Message) string {
		return protocol.EncodeSeal(keys.Seal(SealHeader(msg, view.Workspace, time.Now())))
	}, nil
}

// RegisterPerson pins keys' person key with the broker on socket.
func RegisterPerson(ctx context.Context, socket string, keys *personkey.Keys) (protocol.IdentityView, error) {
	resp, err := Request(ctx, socket, protocol.Message{Type: protocol.TypeOperatorIdentity, MessageID: uuid.NewString(),
		IdentityOp: protocol.IdentityOpRegister, IdentityKey: base64.StdEncoding.EncodeToString(keys.PersonPublic())})
	if err != nil {
		return protocol.IdentityView{}, err
	}
	if resp.Type != protocol.TypeOperatorIdentityResult || resp.Identity == nil {
		return protocol.IdentityView{}, errors.New("the broker didn't register the person key: " + resp.Code + " " + resp.Detail)
	}
	return *resp.Identity, nil
}

// SealHeader is what an operator message's seal signs: an operator_send
// here, or a contact send to a paired workspace's operator or agents.
func SealHeader(msg protocol.Message, workspace string, at time.Time) signing.Header {
	h := signing.Header{MessageID: msg.MessageID, SenderKind: signing.SenderOperator, SenderID: protocol.OperatorID, Workspace: workspace, CreatedAt: at}
	if msg.Type == protocol.TypeOperatorFiles && msg.FilesRequest != nil {
		r := msg.FilesRequest
		ref, offer := r.OfferSealed()
		h.MessageID = r.MessageID
		h.Recipients, h.TextHash = protocol.OfferSealLink(r.Contact, r.To, ref, offer).Recipients(), signing.TextHash(protocol.OfferText(r.Label, r.Text))
		return h
	}
	if msg.Type == protocol.TypeOperatorContact {
		h.Recipients, h.TextHash = protocol.ContactSealLink(msg).Recipients(), signing.TextHash(protocol.ContactSealText(msg))
		if msg.ContactOp == protocol.ContactOpRoomPost && msg.ContactParent != "" {
			h.InReplyTo = protocol.PeerLink{ReplyID: msg.ContactParent, ReplyAuthor: messaging.ReplyByReceiver}.ReplyRef()
		}
		return h
	}
	var body struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(msg.Payload, &body)
	h.Recipients, h.InReplyTo, h.TextHash = protocol.SealRecipients(msg.To, msg.Group, msg.Room), msg.InReplyTo, signing.TextHash(body.Text)
	return h
}

// Request sends one operator request on socket and returns its answer.
func Request(ctx context.Context, socket string, req protocol.Message) (protocol.Message, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", socket)
	if err != nil {
		return protocol.Message{}, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	}
	if err := protocol.WriteFrame(conn, req); err != nil {
		return protocol.Message{}, err
	}
	var resp protocol.Message
	if err := protocol.ReadFrame(bufio.NewReader(conn), &resp); err != nil {
		return protocol.Message{}, err
	}
	return resp, nil
}
