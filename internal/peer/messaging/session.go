package messaging

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// A session is lockstep, one frame then its answer, in four phases after
// the hellos: the dialing side's messages, the other side's messages, then
// each side's read receipts the same way. A side stores what it receives
// before it answers, and records an answer before it sends the next frame,
// so a session lost anywhere leaves only steps that are safe to repeat.

// Frames is a lockstep frame stream: one sender and one receiver at a time.
type Frames interface {
	Send([]byte) error
	Recv() ([]byte, error)
}

// ErrUnsupported is a session with no common protocol version.
var ErrUnsupported = errors.New("messaging: no common protocol version")

// Result is what one session moved.
type Result struct {
	Sent, Received         int // messages answered Stored, either way
	Refused                int // this side's messages the peer refused, recorded
	RefusalsRecorded       int // the peer's messages refused here and recorded for the operator
	ReadsSent, ReadsStored int // read receipts confirmed and received
	// Review outcomes settled by the peer's answer, and taken from it.
	OutcomesSent, OutcomesStored int
	// Consent outcomes (#293) settled by the peer's answer, and taken from it.
	ConsentOutcomesSent, ConsentOutcomesStored int
	// ConsentOutcomesRefused counts this side's outcomes the contact refused;
	// ConsentConflicts are the request IDs this side refused as
	// terminal_conflict (#293), reported, never stored.
	ConsentOutcomesRefused int
	ConsentConflicts       []string
	// DirectoryChanged: what the peer shares changed (#296);
	// DirectoryAcked: the peer answered a directory other than the one it
	// last answered (#305).
	DirectoryChanged, DirectoryAcked bool
	// PresenceChanged: the peer's kind or readers changed (#497).
	PresenceChanged bool
	// NameChanged: the peer's own name changed (#557).
	NameChanged bool
	// Claim notices (#419): those this side sent and had answered, and the
	// peer's this side kept or dropped for good.
	ClaimNoticesSent, ClaimNoticesStored, ClaimNoticesDropped int
	// ClaimedMessages are the messages the stored notices were about, one
	// per notice.
	ClaimedMessages []string
	// ReadMessages are the messages the peer's agents acknowledged.
	ReadMessages []string
	// Join notices for group rooms, at RoomJoinVersion.
	RoomJoinsSent, RoomJoinsStored, RoomJoinsDropped int
	// Leaves of another workspace's rooms, at RoomLeaveVersion (#643).
	RoomLeavesSent, RoomLeavesApplied int
	// Membership states of rooms, at RoomMemberVersion (#663).
	RoomMembersSent, RoomMembersKept int
	// Claim states of messages in rooms, at RoomClaimsVersion.
	RoomClaimsSent, RoomClaimsKept int
	// File pulls (#640): chunks this side received and served, and its
	// pulls the contact refused.
	ChunksReceived, ChunksSent, PullsRefused int
	// Identity statements (#392) this side sent and had answered, and the
	// peer's this side judged.
	IdentitySent, IdentityReceived int
	// IdentityMore: a side had more identity statements than a round
	// carries, so this round carried nothing else.
	IdentityMore bool
}

// Moved reports durable progress: anything stored, refused or confirmed,
// even in a session that then failed.
func (r Result) Moved() bool {
	return r.peerChanged() || r.counted() > 0
}

// Talked: the two sides had something to say to each other, or fetched a
// file. Who they are, what they share and who is around doesn't count, so
// it keeps nobody connected at another's expense (#797).
func (r Result) Talked() bool {
	said := r.Sent + r.Received + r.ReadsSent + r.ReadsStored + r.OutcomesSent + r.OutcomesStored
	claims := r.ClaimNoticesSent + r.ClaimNoticesStored + r.RoomClaimsSent + r.RoomClaimsKept
	return said+claims+r.ChunksReceived+r.ChunksSent > 0
}

// Full: this side sent as much of a kind as a round carries, so more may
// be left. Only settled items count, so rounds that follow for it end.
func (r Result) Full() bool {
	return SessionMessages <= max(r.Sent, r.ReadsSent, r.OutcomesSent, r.ConsentOutcomesSent+r.ConsentOutcomesRefused,
		r.ClaimNoticesSent, r.RoomJoinsSent, r.RoomLeavesSent, r.RoomMembersSent, r.RoomClaimsSent, r.IdentitySent)
}

// peerChanged: what the peer shares or is changed, or it answered a new
// directory (#296, #497). A reader connecting is progress on its own: the
// operator's page refreshes for it.
func (r Result) peerChanged() bool {
	return r.DirectoryChanged || r.DirectoryAcked || r.PresenceChanged || r.NameChanged
}

// counted is every step the session counts.
func (r Result) counted() int {
	messages := r.Sent + r.Received + r.Refused + r.RefusalsRecorded
	receipts := r.ReadsSent + r.ReadsStored
	claims := r.ClaimNoticesSent + r.ClaimNoticesStored + r.ClaimNoticesDropped
	claims += r.RoomJoinsSent + r.RoomJoinsStored + r.RoomJoinsDropped + r.RoomLeavesSent + r.RoomLeavesApplied
	claims += r.RoomMembersSent + r.RoomMembersKept + r.RoomClaimsSent + r.RoomClaimsKept
	return messages + receipts + r.OutcomesSent + r.OutcomesStored + r.consentCounted() + claims + r.IdentitySent + r.IdentityReceived
}

// consentCounted is the consent outcomes settled either way.
func (r Result) consentCounted() int {
	return r.ConsentOutcomesSent + r.ConsentOutcomesStored + r.ConsentOutcomesRefused
}

// Session is one side of one session with one contact. Version is the one
// both sides agreed; OpenDial and OpenServe set it for their own phases,
// and a link's rounds carry it over.
type Session struct {
	Frames  Frames
	Store   Store
	Contact string
	Now     func() time.Time
	Version byte
	pairing sessionPairing // read from Store when the session opens
}

// maxVersion is the highest version this side speaks with its store: a
// store without consent stops at findings, one without outcomes at review
// requests, one without routing at the live version.
func (s Session) maxVersion() byte {
	if consentCapable(s.Store) {
		return sealVersionFor(s.Store)
	}
	switch s.Store.(type) {
	case OutcomeStore:
		return FindingsVersion
	case RoutingStore:
		return ReviewVersion
	}
	return LiveVersion
}

// routing is the store's routing half, when the agreed version uses it.
func (s Session) routing() (RoutingStore, bool) {
	if s.Version < RoutingVersion {
		return nil, false
	}
	r, ok := s.Store.(RoutingStore)
	return r, ok
}

// Dial runs the dialing side: its hello, its messages, the peer's, then the
// receipts the same way.
func (s Session) Dial(ctx context.Context) (Result, error) {
	r, _, err := s.OpenDial(ctx)
	return r, err
}

// Serve runs the side that was dialed.
func (s Session) Serve(ctx context.Context) (Result, error) {
	r, _, err := s.OpenServe(ctx)
	return r, err
}

// OpenDial is Dial, also reporting the version both sides speak: at
// LiveVersion the session may stay open (OfferLive).
func (s Session) OpenDial(ctx context.Context) (Result, byte, error) {
	return s.open(ctx, true)
}

// OpenServe is Serve, also reporting the version both sides speak.
func (s Session) OpenServe(ctx context.Context) (Result, byte, error) {
	return s.open(ctx, false)
}

// open agrees the version and, from PairingVersion on, the pairing, then
// runs the phases; a session that agrees nothing exchanges nothing more.
func (s Session) open(ctx context.Context, dialer bool) (Result, byte, error) {
	s, err := s.agree(ctx, dialer)
	if err != nil {
		return Result{}, 0, err
	}
	r, err := s.phases(ctx, dialer)
	return r, s.Version, err
}

// agree runs the hellos and the pairing exchange, then records the agreed
// version, all before any application phase. The store's pairing and
// ceiling are read before its errors are marked.
func (s Session) agree(ctx context.Context, dialer bool) (Session, error) {
	s.pairing = pairingOf(s.Store)
	max := s.maxVersion()
	s.Store = wrapStore(s.Store)
	version, err := s.hello(helloSide{dialer, max})
	if err != nil {
		return s, err
	}
	s.Version = version
	if err := s.exchangePairing(dialer); err != nil {
		return s, err
	}
	return s, s.pairing.record(ctx, version)
}

// helloSide is this side of the hellos: whether it dials, and the highest
// version it speaks.
type helloSide struct {
	dialer bool
	max    byte
}

// hello is this side's half of the hellos.
func (s Session) hello(h helloSide) (byte, error) {
	if h.dialer {
		return s.offerHello(h.max)
	}
	return s.answerHello(h.max)
}

// OfferLive, after a LiveVersion first round, says whether the dialing side
// wants to stay connected, and reports whether both will.
func (s Session) OfferLive(want bool) (bool, error) {
	if err := s.send(EncodeLive(want)); err != nil {
		return false, err
	}
	frame, err := s.Frames.Recv()
	if err != nil {
		return false, err
	}
	on, err := DecodeLive(frame)
	return want && on, err
}

// AnswerLive is the dialed side's half: it stays only if both can.
func (s Session) AnswerLive(can bool) (bool, error) {
	return s.AnswerLiveWith(func() bool { return can })
}

// AnswerLiveWith is AnswerLive for a side that takes a place for the
// connection only when the other wants to stay: take reports whether it has
// one.
func (s Session) AnswerLiveWith(take func() bool) (bool, error) {
	frame, err := s.Frames.Recv()
	if err != nil {
		return false, err
	}
	want, err := DecodeLive(frame)
	if err != nil {
		return false, err
	}
	on := want && take()
	return on, s.send(EncodeLive(on))
}

// phase is one side of a phase: sending or receiving.
type phase func(context.Context, *Result) error

// phases runs the phases in order, each a pair the dialer opens: messages,
// read receipts, and from RoutingVersion on agent acknowledgments and the
// directories.
func (s Session) phases(ctx context.Context, dialer bool) (Result, error) {
	var r Result
	for i, step := range s.steps(dialer) {
		if err := step.run(ctx, &r); err != nil {
			return r, &PhaseError{Phase: step.name, Version: s.Version, Err: err}
		}
		// Identity statements still owed either way: no application frame
		// in this round, so none is judged before them (#392). The next
		// round starts with identity again.
		if i == 1 && r.IdentityMore {
			return r, nil
		}
	}
	return r, nil
}

// steps are the phases in this side's order: in each pair, the dialer
// sends first.
func (s Session) steps(dialer bool) []step {
	steps := make([]step, 0, 24)
	for _, pair := range s.phasePairs() {
		first, then := pair.send, pair.receive
		if !dialer {
			first, then = then, first
		}
		steps = append(steps, step{pair.name, first}, step{pair.name, then})
	}
	return steps
}

// step is one side of a named phase.
type step struct {
	name string
	run  phase
}

// phasePair is a phase both ways, which the agreed version and the store
// may or may not carry. Its name is for the log.
type phasePair struct {
	name          string
	on            bool
	send, receive phase
}

// phasePairs is the session's phases in order.
// Identity statements come first (#392): a revocation is judged before any
// message from the device it revokes. Names come next (#557), still before
// any message, so a message is never shown under a stale name.
func (s Session) phasePairs() []phasePair {
	_, identity := s.identity()
	_, names := s.names()
	_, routing := s.routing()
	_, presence := s.presence()
	_, outcomes := s.outcomes()
	_, consent := s.consent()
	_, claims := s.claims()
	_, joins := s.roomJoins()
	_, offers := s.offers()
	return slices.DeleteFunc([]phasePair{
		{"identity", identity, s.sendIdentity, s.receiveIdentity},
		{"names", names, s.sendName, s.receiveName},
		{"messages", true, s.sendMessages, s.receiveMessages},
		{"reads", true, s.sendReads, s.receiveReads},
		{"agent reads", routing, s.sendAgentReads, s.receiveAgentReads},
		{"directory", routing, s.sendDirectory, s.receiveDirectory},
		{"presence", presence, s.sendPresence, s.receivePresence},
		{"review outcomes", outcomes, s.sendOutcomes, s.receiveOutcomes},
		{"consent outcomes", consent, s.sendConsentOutcomes, s.receiveConsentOutcomes},
		{"claims", claims, s.sendClaimNotices, s.receiveClaimNotices},
		{"rooms", joins, s.sendRoomJoins, s.receiveRoomJoins},
		{"files", offers, s.sendPulls, s.servePulls},
	}, func(p phasePair) bool { return !p.on })
}

func (s Session) offerHello(max byte) (byte, error) {
	if err := s.send(EncodeHello(Hello{Min: s.pairing.min, Max: max})); err != nil {
		return 0, err
	}
	frame, err := s.Frames.Recv()
	if err != nil {
		return 0, err
	}
	if kind, _ := Kind(frame); kind == FrameUnsupported {
		if _, err := DecodeUnsupported(frame); err != nil {
			return 0, err // a malformed answer is a protocol error, not a version one
		}
		return 0, ErrUnsupported
	}
	h, err := DecodeHello(frame)
	if err != nil {
		return 0, err
	}
	return s.common(h, max)
}

func (s Session) answerHello(max byte) (byte, error) {
	frame, err := s.Frames.Recv()
	if err != nil {
		return 0, err
	}
	h, err := DecodeHello(frame)
	if err != nil {
		return 0, err
	}
	version, err := s.common(h, max)
	if err != nil {
		s.send(EncodeUnsupported(Unsupported{Min: s.pairing.min, Max: max}))
		return 0, err
	}
	return version, s.send(EncodeHello(Hello{Min: s.pairing.min, Max: max}))
}

// common is the highest version both sides speak, from this side's
// pairing minimum.
func (s Session) common(h Hello, max byte) (byte, error) {
	if h.Max < s.pairing.min || h.Min > max {
		return 0, ErrUnsupported
	}
	return min(h.Max, max), nil
}

func (s Session) send(frame []byte, err error) error {
	if err != nil {
		return err
	}
	return s.Frames.Send(frame)
}

// sendMessages offers this side's oldest queued messages and records each
// answer before sending the next.
func (s Session) sendMessages(ctx context.Context, r *Result) error {
	rows, err := s.offer(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		stored, err := s.sendMessage(ctx, row.Message)
		if err != nil {
			return err
		}
		if stored {
			r.Sent++
		} else {
			r.Refused++
		}
	}
	return s.send(EncodeEnd())
}

// offer is this session's messages to send: routed ones only when the
// agreed version carries them.
func (s Session) offer(ctx context.Context) ([]Row, error) {
	l := SessionLimit
	l.Version = s.Version
	return s.Store.Offer(ctx, s.Contact, s.Now(), l)
}

// sendMessage sends one message and records the peer's answer: stored,
// held there for its operator, or refused.
func (s Session) sendMessage(ctx context.Context, m Message) (bool, error) {
	if err := s.carriesRefs(ctx, m); err != nil {
		return false, err
	}
	if err := s.carriesRoom(ctx, m); err != nil {
		return false, err
	}
	inner, err := encoderOf(m)(m)
	if err != nil {
		return false, err
	}
	if err := s.send(s.sealFrame(ctx, m, inner)); err != nil {
		return false, err
	}
	frame, err := s.Frames.Recv()
	if err != nil {
		return false, err
	}
	return s.recordAnswer(ctx, m.ID, frame)
}

// encoderOf is the frame a message goes as: one with a room (around the
// frame it would go as without), one with file references, a review
// request, a message routed to agents, or a message to the operator.
func encoderOf(m Message) func(Message) ([]byte, error) {
	switch {
	case hasRoom(m):
		return EncodeRoom
	case len(m.Offers) > 0:
		return EncodeOffers
	case len(m.Files) > 0:
		return EncodeRefs
	case m.Review != nil:
		return EncodeReviewAsk
	case m.Routed():
		return EncodeRouted
	}
	return EncodeMessage
}

// recordAnswer records the peer's answer to message id; stored is false
// for a refusal.
func (s Session) recordAnswer(ctx context.Context, id string, frame []byte) (bool, error) {
	switch kind, _ := Kind(frame); kind {
	case FrameRefused:
		return false, s.recordRefusal(ctx, id, frame)
	case FrameHeld:
		return true, s.recordHeld(ctx, id, frame) // stored there: never offered again
	}
	ack, err := DecodeStored(frame)
	if err != nil {
		return false, err
	}
	if ack.ID != id {
		return false, fmt.Errorf("%w: answer for another message", ErrProtocol)
	}
	return true, s.Store.Delivered(ctx, s.Contact, id, s.Now())
}

func (s Session) recordRefusal(ctx context.Context, id string, frame []byte) error {
	refusal, err := DecodeRefused(frame)
	if err != nil {
		return err
	}
	if refusal.ID != id {
		return fmt.Errorf("%w: answer for another message", ErrProtocol)
	}
	return s.Store.Refused(ctx, s.Contact, refusal)
}

// receiveMessages stores the peer's messages and answers each one, within
// the session bounds, until its End.
func (s Session) receiveMessages(ctx context.Context, r *Result) error {
	count, bytes := 0, 0
	for {
		frame, err := s.Frames.Recv()
		if err != nil {
			return err
		}
		kind, _ := Kind(frame)
		if kind == FrameEnd {
			return DecodeEnd(frame)
		}
		m, err := s.decodeMessage(kind, frame)
		if err != nil {
			return err
		}
		if count, bytes = count+1, bytes+len(m.Text); count > SessionMessages || bytes > SessionBytes {
			return fmt.Errorf("%w: more than a session carries", ErrProtocol)
		}
		if err := s.answerMessage(ctx, m, r); err != nil {
			return err
		}
	}
}

// decodeMessage reads a Message, or a routed one at RoutingVersion.
func (s Session) decodeMessage(kind byte, frame []byte) (Message, error) {
	if kind == FrameSealed && s.Version >= SealVersion {
		return s.decodeSealed(frame)
	}
	if kind == FrameCopySealed && s.Version >= CopySealVersion {
		return s.decodeCopySealed(frame)
	}
	if decode := frameDecoders[kind]; decode.version != 0 && s.Version >= decode.version {
		m, err := decode.decode(frame)
		if err != nil {
			return m, err
		}
		return m, s.carriesRoom(context.Background(), m) // a person only from RoomPersonVersion, the operator flag from EveryoneVersion
	}
	return DecodeMessage(frame)
}

// frameDecoders are the message frames of later versions, from the version
// that carries each.
var frameDecoders = map[byte]struct {
	version byte
	decode  func([]byte) (Message, error)
}{
	FrameRouted:    {RoutingVersion, DecodeRouted},
	FrameReviewAsk: {ReviewVersion, DecodeReviewAsk},
	FrameRefs:      {RefsVersion, DecodeRefs},
	FrameRoom:      {RoomVersion, DecodeRoom},
	FrameOffers:    {OfferVersion, DecodeOffers},
}

// answerMessage stores, then answers; a store failure ends the session
// without an answer, so the peer offers the message again.
func (s Session) answerMessage(ctx context.Context, m Message, r *Result) error {
	answer, err := acceptAt(ctx, s.Store, s.Version, acceptCall{s.Contact, m, s.Now()})
	if err != nil {
		return err
	}
	if !answer.Stored {
		if answer.Recorded {
			r.RefusalsRecorded++ // counted before the answer: a lost reply still moved
		}
		return s.send(EncodeRefused(Refused{ID: m.ID, Refusal: answer.Refusal}))
	}
	r.Received++
	if answer.Held {
		return s.answerHeld(m.ID, answer)
	}
	return s.send(EncodeStored(Stored{ID: m.ID}))
}

// sendReads sends this side's pending read receipts, confirming each on its
// answer.
func (s Session) sendReads(ctx context.Context, r *Result) error {
	ids, err := s.Store.PendingReads(ctx, s.Contact, SessionMessages)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.sendRead(ctx, id); err != nil {
			return err
		}
		r.ReadsSent++
	}
	return s.send(EncodeEnd())
}

func (s Session) sendRead(ctx context.Context, id string) error {
	if err := s.send(EncodeRead(Read{ID: id})); err != nil {
		return err
	}
	frame, err := s.Frames.Recv()
	if err != nil {
		return err
	}
	ack, err := DecodeReadStored(frame)
	if err != nil {
		return err
	}
	if ack.ID != id {
		return fmt.Errorf("%w: answer for another receipt", ErrProtocol)
	}
	return s.Store.ReadConfirmed(ctx, s.Contact, id)
}

// receiveReads records the peer's receipts, answering each, until its End.
func (s Session) receiveReads(ctx context.Context, r *Result) error {
	for count := 0; ; count++ {
		frame, err := s.Frames.Recv()
		if err != nil {
			return err
		}
		if kind, _ := Kind(frame); kind == FrameEnd {
			return DecodeEnd(frame)
		}
		if count >= SessionMessages {
			return fmt.Errorf("%w: more receipts than a session carries", ErrProtocol)
		}
		read, err := DecodeRead(frame)
		if err != nil {
			return err
		}
		if err := s.Store.PeerRead(ctx, s.Contact, read.ID, s.Now()); err != nil {
			return err
		}
		r.ReadsStored++
		if err := s.send(EncodeReadStored(ReadStored{ID: read.ID})); err != nil {
			return err
		}
	}
}
