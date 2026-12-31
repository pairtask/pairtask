package hub

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/peer/firstcontact"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
)

// Redemption (#178): the operator redeems another workspace's code. The hub
// records the redemption durably, answers at once, and a worker dials the
// destination, runs first contact and the exchange, and settles the record.
// The code lives only in that worker's memory: it is never audited, logged,
// stored or echoed.

const (
	// AttemptBudget bounds one redemption's or inbound connection's network
	// work, matching the invitation's attempt timeout.
	AttemptBudget = 30 * time.Second
	// PairingGrace is how long settling may outlast the network work,
	// including at shutdown.
	PairingGrace = 10 * time.Second
)

// PairingConfig wires redemption. A nil Dial or Exchanger makes redeem
// unavailable; the rest of pairing still works.
type PairingConfig struct {
	Dial      func(ctx context.Context, destination string) (net.Conn, error)
	Exchanger peer.Exchanger
	Name      string // the name we pair under; "workspace" if empty
	Clock     func() time.Time
	// SettleTick drives automatic settlement passes; nil ticks every
	// SettleInterval. Tests send on it instead of waiting.
	SettleTick <-chan time.Time
	// After times the early passes after a redemption (SettleSoon); nil is
	// time.After. Tests replace it instead of waiting.
	After func(time.Duration) <-chan time.Time
	// MessageTick drives message sync passes (#210); nil ticks every
	// MessageActiveInterval.
	MessageTick <-chan time.Time
	// InviteBind checks that a new invite's address can be listened at
	// (#494), refusing the invite if not; nil takes any address.
	InviteBind func(destination string) error
}

// PairingEndpoint is what an inbound pairing connection needs, read as one
// snapshot.
type PairingEndpoint struct {
	Identity *peer.WorkspaceIdentity
	Inviter  *peer.Inviter
	Joiner   *peer.Joiner
	Clock    func() time.Time
	// ContactPins accepts a contact connection only from an identity with a
	// pairing request here.
	ContactPins func(fingerprint string) bool
	// Changed reports durable pairing state changed by an inbound
	// connection; safe from any goroutine.
	Changed func()
	// RequestMark is the durable state of fingerprint's request, to compare
	// around an inbound settlement.
	RequestMark func(fingerprint string) string
	// MessagePins accepts a message session only from a confirmed contact
	// this side hasn't paused (#210, #276); Admit is the only way to its
	// store, bound to the contact's generation; BeginMessages claims a
	// contact for one round of messages, inbound or outbound, or reports it
	// busy, and BeginControl for one control session.
	MessagePins   func(fingerprint string) bool
	Admit         func(ctx context.Context, contact string) (messaging.Store, error)
	BeginMessages func(contact string) (end func(moved bool), ok bool)
	BeginControl  func(contact string) (end func(moved bool), ok bool)
	// ControlPins accepts a control session from any contact row this side
	// retains, paused or unpaired included (#276); AdmitControl binds its
	// store within the contact's bound on control sessions, and
	// ControlDone records what the session did, and the error that ended it.
	ControlPins  func(fingerprint string) bool
	AdmitControl func(ctx context.Context, contact string) (messaging.ControlStore, error)
	ControlDone  func(ctx context.Context, s messaging.ControlStore, r messaging.ControlResult, err error)
	// ClaimLink claims a serving live link for contact after a first round
	// agreed to stay open, replacing one still open for it (#222).
	// ClaimRoom is the same after a round of conversation, for which a
	// quiet link gives way (#797).
	ClaimLink func(contact string) (*LiveClaim, bool)
	ClaimRoom func(contact string) (*LiveClaim, bool)
	// SpacePins admits a space connect's handshake: any valid identity,
	// while spaces are configured; membership is checked after it.
	SpacePins func(fingerprint string) bool
	// SpaceConnect answers a member's connect: peerLeaf is the dialer's
	// identity from the handshake.
	SpaceConnect func(ctx context.Context, peerLeaf string, req space.ConnectRequest) space.ConnectAnswer
}

// pairingWiring is the hub's pairing state beyond the invitation itself.
// cfg is set before Run; joiner belongs to the Run goroutine; the rest is
// safe from any goroutine.
type pairingWiring struct {
	cfg       PairingConfig
	joiner    *peer.Joiner
	endpoint  atomic.Pointer[PairingEndpoint]
	redeeming atomic.Bool
	workers   workerGroup
	runCtx    context.Context
	settle    settleState
	changed   chan struct{}          // one pending background announcement, coalescing the rest
	dirty     atomic.Bool            // pairing state changed since the last pairing_changed
	name      atomic.Pointer[string] // the name we pair under now; cfg.Name until renamed
}

func defaultPairingConfig() PairingConfig {
	return PairingConfig{Name: "workspace", Clock: time.Now}
}

// SetPairing configures redemption and inbound pairing. Call it before Run.
func (h *Hub) SetPairing(cfg PairingConfig) {
	if cfg.Clock == nil {
		cfg.Clock = time.Now
	}
	if cfg.Name == "" {
		cfg.Name = peer.DefaultPairingName
	}
	cfg.Dial = h.relayAware(cfg.Dial)
	h.pair.cfg = cfg
	h.pair.name.Store(&cfg.Name)
}

// SetPairingName renames this workspace for what it pairs and announces
// from now on; an empty name is the default. Safe from any goroutine.
func (h *Hub) SetPairingName(name string) {
	if name == "" {
		name = peer.DefaultPairingName
	}
	h.pair.name.Store(&name)
}

// pairingName is the name this workspace pairs under now.
func (h *Hub) pairingName() string {
	if name := h.pair.name.Load(); name != nil {
		return *name
	}
	return h.pair.cfg.Name
}

// PairingEndpoint is the identity and inviter for an inbound pairing
// connection, once the workspace identity has loaded. Safe from any
// goroutine.
func (h *Hub) PairingEndpoint() (PairingEndpoint, error) {
	ep := h.pair.endpoint.Load()
	if ep == nil {
		return PairingEndpoint{}, peer.ErrIdentityUnavailable
	}
	return *ep, nil
}

// RecoverJoins marks redemptions interrupted before verification
// unverified. Call it once at startup, before Run and any listener.
func (h *Hub) RecoverJoins(ctx context.Context) (int, error) {
	return h.store.RecoverJoins(ctx, h.pair.cfg.Clock())
}

func (h *Hub) redeemAvailable() bool {
	return h.pair.cfg.Dial != nil && h.pair.cfg.Exchanger != nil
}

// publishIdentity builds the joiner and the inbound endpoint for a loaded
// identity; it runs in the Run goroutine.
func (h *Hub) publishIdentity(id *peer.WorkspaceIdentity) {
	cfg := h.pair.cfg
	if joiner, err := peer.NewJoiner(cfg.Exchanger, h.joinStore(), id, cfg.Clock, rand.Reader); err == nil {
		joiner.SetFailureCause(PairingCause)
		h.pair.joiner = joiner
	}
	if h.pairing == nil {
		return
	}
	if inviter, err := peer.NewInviter(cfg.Exchanger, h.pairing, id); err == nil {
		h.pair.endpoint.Store(&PairingEndpoint{Identity: id, Inviter: inviter, Joiner: h.pair.joiner, Clock: cfg.Clock,
			ContactPins: h.contactPins, Changed: h.PairingChanged, RequestMark: h.requestMark,
			MessagePins: h.messagePins, Admit: h.admit, BeginMessages: h.answerMessages, BeginControl: h.beginControl,
			ControlPins: h.controlPins, AdmitControl: h.admitControl, ControlDone: h.controlDone,
			ClaimLink: h.ClaimLink, ClaimRoom: h.ClaimRoom, SpacePins: spaceResponder{h, id}.pins, SpaceConnect: spaceResponder{h, id}.answer})
	}
}

// contactPins reports a pairing request held for fingerprint, in any state.
func (h *Hub) contactPins(fingerprint string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), PairingGrace)
	defer cancel()
	_, found, err := h.store.Request(ctx, fingerprint)
	return err == nil && found
}

// requestMark is a request's state and delivery, or why it can't be read.
func (h *Hub) requestMark(fingerprint string) string {
	ctx, cancel := context.WithTimeout(context.Background(), PairingGrace)
	defer cancel()
	r, found, err := h.store.Request(ctx, fingerprint)
	if err != nil || !found {
		return "unread"
	}
	return string(r.State) + " " + r.DeliveredAt.UTC().Format(time.RFC3339Nano)
}

// beginPairing runs at Run's start. With pairing wired, loading the
// identity now lets inbound pairing work before any operator request;
// otherwise the first pairing request loads it. Requests a contact had
// held here before a restart are where the operator's view starts (#293).
func (h *Hub) beginPairing(ctx context.Context) {
	h.pair.runCtx = ctx
	h.noteConsent(ctx)
	if h.pair.cfg.Exchanger != nil {
		h.loadIdentity(ctx)
	}
	if h.redeemAvailable() {
		h.startSettleWorker(ctx)
		h.startMessageWorker(ctx)
	}
}

// settlePairing ends redemption workers at shutdown: their network work is
// already cancelled with Run's context, and settling gets PairingGrace.
func (h *Hub) settlePairing() {
	done := make(chan struct{})
	go func() {
		h.pair.workers.closeAndWait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(PairingGrace):
		h.log.Warn("pairing redemption still settling at shutdown")
	}
}

// redeemFields refuses the redemption fields on any other operation, before
// its audit, so a code can never be carried into one; a declared repair
// belongs to open and redeem only, and must be an identity key.
func redeemFields(msg protocol.Message) *routingError {
	fields := []string{msg.PairingDestination, msg.PairingCode, msg.PairingName, msg.PairingLink}
	if msg.PairingOp != protocol.PairingOpRedeem && slices.ContainsFunc(fields, func(f string) bool { return f != "" }) {
		return &routingError{protocol.ErrMalformedFrame, "pairing_destination, pairing_code, pairing_link and pairing_name belong to redeem only"}
	}
	if linkWithAddress(msg) {
		return &routingError{protocol.ErrMalformedFrame, "pairing_link replaces pairing_destination and pairing_code"}
	}
	if msg.PairingOperation != "" && !slices.Contains(decisionOps, msg.PairingOp) {
		return &routingError{protocol.ErrMalformedFrame, "pairing_operation belongs to accept and reject only"}
	}
	if msg.PairingDiscoverable && msg.PairingOp != protocol.PairingOpOpen {
		return &routingError{protocol.ErrMalformedFrame, "pairing_discoverable belongs to open only"}
	}
	return repairField(msg)
}

// decisionOps are the operations that decide a listed request.
var decisionOps = []string{protocol.PairingOpAccept, protocol.PairingOpReject}

// linkWithAddress: a redeem names an invite link and an address or code too.
func linkWithAddress(msg protocol.Message) bool {
	if msg.PairingLink == "" {
		return false
	}
	return msg.PairingDestination != "" || msg.PairingCode != ""
}

// repairOps are the operations that may declare a repair.
var repairOps = []string{protocol.PairingOpOpen, protocol.PairingOpRedeem}

// repairField refuses a declared repair on another operation, or one that
// names no identity key.
func repairField(msg protocol.Message) *routingError {
	if msg.PairingRepair == "" {
		return nil
	}
	if !slices.Contains(repairOps, msg.PairingOp) {
		return &routingError{protocol.ErrMalformedFrame, "pairing_repair belongs to open and redeem only"}
	}
	if peer.ValidIdentityKey(msg.PairingRepair) != nil {
		return &routingError{protocol.ErrMalformedFrame, "pairing_repair must be a full identity key"}
	}
	return nil
}

func (h *Hub) redeemRequest(msg protocol.Message) (peer.JoinRequest, *routingError) {
	req := peer.JoinRequest{OperationID: msg.MessageID, Destination: msg.PairingDestination, Name: msg.PairingName, Code: []byte(msg.PairingCode),
		Repair: msg.PairingRepair}
	if msg.PairingLink != "" {
		// An invite link (#494): its destination, its secret as the code,
		// and its inviter pinned. The link is never kept or echoed.
		link, err := peer.ParseInviteLink(msg.PairingLink)
		if err != nil {
			return req, &routingError{protocol.ErrMalformedFrame, "invalid pairing_link: not a valid invite link"}
		}
		req.Destination, req.Code, req.Link = link.Destination, nil, &link
	}
	if req.Name == "" {
		req.Name = h.pairingName()
	}
	if msg.MessageID == "" {
		return req, &routingError{protocol.ErrMalformedFrame, "redeem needs a message_id"}
	}
	if peer.CheckDestination(req.Destination) != nil {
		return req, &routingError{protocol.ErrMalformedFrame, "invalid_destination: want host:port"}
	}
	if err := peer.CheckJoinRequest(req); err != nil {
		return req, &routingError{protocol.ErrMalformedFrame, "invalid redeem: the code must be 4 to 18 digits (or an invite link), the name at most 64 printable bytes"}
	}
	return req, nil
}

// operatorRedeem records a redemption and starts its worker. A known
// operation ID is a replay and only reports the stored state.
func (h *Hub) operatorRedeem(ctx context.Context, req operatorRequest) protocol.Message {
	msg := req.msg
	join, rerr := h.redeemRequest(msg)
	if rerr != nil {
		return rerr.frame(msg.MessageID)
	}
	if known, found, err := h.store.GetJoin(ctx, join.OperationID); err != nil || found {
		return h.replayRedeem(known, join, err).frameOr(msg.MessageID, known)
	}
	if rerr := h.redeemAdmission(ctx); rerr != nil {
		return rerr.frame(msg.MessageID)
	}
	auditID, err := h.store.RecordOperatorAudit(ctx, store.OperatorAudit{Action: "pairing redeem", PrincipalUID: req.uid,
		MessageID: msg.MessageID, Scope: join.Destination, Result: store.AuditPending})
	if err != nil {
		return (&routingError{protocol.ErrInternal, "operator audit unavailable; nothing redeemed"}).frame(msg.MessageID)
	}
	pending, rec, err := h.pair.joiner.Begin(ctx, join)
	if err != nil {
		rerr := pairingError(err)
		h.finishAudit(ctx, auditID, store.AuditOutcome{Result: store.AuditRejected, Detail: rerr.detail})
		return rerr.frame(msg.MessageID)
	}
	if pending != nil {
		h.startRedeem(pending, join.Destination)
	}
	h.finishAudit(ctx, auditID, store.AuditOutcome{Result: store.AuditAccepted})
	return joinResult(msg.MessageID, rec)
}

// redeemReply is a replay's answer: the stored join, or why not.
type redeemReply struct{ rerr *routingError }

func (r redeemReply) frameOr(messageID string, known peer.JoinRecord) protocol.Message {
	if r.rerr != nil {
		return r.rerr.frame(messageID)
	}
	return joinResult(messageID, known)
}

func (h *Hub) replayRedeem(known peer.JoinRecord, join peer.JoinRequest, err error) redeemReply {
	if err != nil {
		return redeemReply{&routingError{protocol.ErrInternal, "pairing state unavailable"}}
	}
	same := []bool{known.Destination == join.Destination, known.JoinerName == join.Name, known.Repair == join.Repair}
	if slices.Contains(same, false) {
		return redeemReply{&routingError{protocol.ErrPairing, "join_conflict"}}
	}
	return redeemReply{}
}

// redeemAdmission refuses a new redemption before anything is written.
func (h *Hub) redeemAdmission(ctx context.Context) *routingError {
	if !h.redeemAvailable() {
		return &routingError{protocol.ErrPairing, "redeem_unavailable"}
	}
	if problem := h.loadIdentity(ctx); problem != "" {
		return &routingError{protocol.ErrPairing, problem}
	}
	if h.pair.joiner == nil {
		return &routingError{protocol.ErrPairing, "redeem_unavailable"}
	}
	if h.pair.redeeming.Load() {
		return &routingError{protocol.ErrPairing, "redeem_busy"}
	}
	return nil
}

func joinResult(messageID string, r peer.JoinRecord) protocol.Message {
	view := joinView(r)
	return protocol.Message{Type: protocol.TypeOperatorPairingResult, MessageID: messageID, PairingJoin: &view}
}

func joinView(r peer.JoinRecord) protocol.PairingJoinView {
	return protocol.PairingJoinView{OperationID: r.OperationID, State: string(r.State), Destination: r.Destination, Name: r.JoinerName,
		Peer: r.Peer, InvitationID: r.InvitationID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		RetiredAt: timeOrNil(r.RetiredAt), DecisionConfirmedAt: timeOrNil(r.DecisionConfirmedAt), RedeemError: r.RedeemError}
}

// timeOrNil omits a timestamp that is still unset.
func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// settledJoinView adds the last settlement's fixed cause.
func (h *Hub) settledJoinView(r peer.JoinRecord) protocol.PairingJoinView {
	view := joinView(r)
	view.SettleError = h.pair.settle.failure(r.OperationID)
	return view
}

// startRedeem runs one redemption off the Run goroutine. Its network work is
// bounded by AttemptBudget and cancelled at shutdown; its store writes are
// not cancelled with it, so the outcome is always settled durably.
func (h *Hub) startRedeem(pending *peer.PendingJoin, destination string) {
	ep := h.pair.endpoint.Load()
	cfg, runCtx := h.pair.cfg, h.pair.runCtx
	h.pair.redeeming.Store(true)
	if !h.pair.workers.Go(func() {
		defer h.pair.redeeming.Store(false)
		netCtx, cancelNet := context.WithTimeout(runCtx, AttemptBudget)
		defer cancelNet()
		storeCtx, cancelStore := context.WithTimeout(context.WithoutCancel(runCtx), AttemptBudget+PairingGrace)
		defer cancelStore()
		rec, err := redemption{cfg: cfg, ep: ep, pending: pending, destination: destination}.run(netCtx, storeCtx)
		if rec.OperationID == "" {
			h.log.Warn("pairing redemption not settled", "cause", PairingCause(err))
			return
		}
		h.PairingChanged()
		h.log.Info("pairing redemption ended", "operation", rec.OperationID, "state", rec.State, "cause", PairingCause(err))
		if settleCandidate(rec) {
			h.settleSoon(runCtx, rec.OperationID)
		}
	}) {
		h.pair.redeeming.Store(false) // shutdown began: nothing redeems
	}
}

// pairingCauses name why a redemption or an inbound attempt ended, without
// any provider or peer text, which could carry anything.
var pairingCauses = []struct {
	err   error
	cause string
}{
	{peer.ErrPeerTooOld, protocol.ErrPairingPeerTooOld}, // before exchange_failed, which wraps it on the joiner
	{peer.ErrJoinOutcomeUnknown, "outcome_unknown"},
	{peer.ErrJoinRefused, "refused"},
	{context.DeadlineExceeded, protocol.CauseTimeout},
	{context.Canceled, "cancelled"},
	{peer.ErrExchangeFailed, "exchange_failed"},
	{peer.ErrSelfPairing, "self_pairing"},
	{peer.ErrPeerMismatch, "peer_mismatch"},
	{peer.ErrPairingProtocol, "protocol_error"},
	{firstcontact.ErrFirstContact, "first_contact"},
	{peer.ErrNoInvitation, "no_invitation"},
	{peer.ErrInvitationExpired, "invitation_expired"},
	{peer.ErrInvitationBusy, "invitation_busy"},
	{peer.ErrInvitationExhausted, "invitation_exhausted"},
	{peer.ErrInvitationConsumed, "invitation_consumed"},
	{peer.ErrInvitationCancelled, "invitation_cancelled"},
	{peer.ErrExchangeUnavailable, "exchange_unavailable"},
}

// PairingCause is a fixed token for why pairing work ended, safe to log.
func PairingCause(err error) string {
	if err == nil {
		return "none"
	}
	var refusal *peer.JoinRefusal
	if errors.As(err, &refusal) {
		return refusal.SafeReason()
	}
	for _, c := range pairingCauses {
		if errors.Is(err, c.err) {
			return c.cause
		}
	}
	var dial dialError
	if errors.As(err, &dial) {
		return dialCause(dial)
	}
	return "other"
}

// redemption is one worker's redemption: where to dial and as whom.
type redemption struct {
	cfg         PairingConfig
	ep          *PairingEndpoint
	pending     *peer.PendingJoin
	destination string
}

func (r redemption) run(netCtx, storeCtx context.Context) (peer.JoinRecord, error) {
	if r.ep == nil {
		return r.pending.Abandon(storeCtx, peer.ErrIdentityUnavailable)
	}
	raw, err := r.cfg.Dial(netCtx, r.destination)
	if err != nil {
		return r.pending.Abandon(storeCtx, dialError{err})
	}
	conn, err := firstcontact.Client(netCtx, raw, r.ep.Identity, r.ep.Clock)
	if err != nil {
		return r.pending.Abandon(storeCtx, err)
	}
	defer conn.Close()
	return r.pending.Run(storeCtx, conn.Frames(netCtx), conn.Connection())
}

// joinsSnapshot adds this workspace's redemptions, newest first.
func (h *Hub) joinsSnapshot(ctx context.Context, snapshot *protocol.PairingSnapshot) error {
	joins, err := h.store.Joins(ctx)
	if err != nil {
		return err
	}
	slices.SortFunc(joins, newestJoinFirst)
	snapshot.Joins, snapshot.JoinsTotal = []protocol.PairingJoinView{}, len(joins)
	if len(joins) > protocol.ListedPairingJoins {
		joins, snapshot.JoinsTruncated = joins[:protocol.ListedPairingJoins], true
	}
	unpaired := unpairedSince(snapshot.Contacts)
	for _, j := range joins {
		view := h.settledJoinView(j)
		if err := h.joinKind(ctx, &view, unpaired); err != nil {
			return err
		}
		snapshot.Joins = append(snapshot.Joins, view)
	}
	snapshot.RedeemAvailable = h.redeemAvailable()
	return nil
}

func newestJoinFirst(a, b peer.JoinRecord) int {
	if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
		return c
	}
	return strings.Compare(a.OperationID, b.OperationID)
}

// joinStatus is status for one redemption, listed or not.
func (h *Hub) joinStatus(ctx context.Context, opID string) (*protocol.PairingJoinView, *routingError) {
	r, found, err := h.store.GetJoin(ctx, opID)
	if err != nil {
		return nil, &routingError{protocol.ErrInternal, "pairing state unavailable"}
	}
	if !found {
		return nil, &routingError{protocol.ErrPairing, "no_join"}
	}
	view := h.settledJoinView(r)
	return &view, nil
}
