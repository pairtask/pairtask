package hub

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/peer/firstcontact"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Messages between paired workspaces (#210). Exactly one side dials each
// contact: the one holding its address, or, when both do after pairing both
// ways, the lower fingerprint. It syncs in short sessions; the other side
// only answers, and knocks when it has something to send (contact_knock.go). A
// contact has at most one session at a time, inbound or outbound.

const (
	// MessageBudget bounds one session's network work.
	MessageBudget = 30 * time.Second
	// Sync intervals: while anything is waiting or there was recent traffic,
	// and otherwise.
	MessageActiveInterval = 30 * time.Second
	MessageIdleInterval   = 5 * time.Minute
	messageRecent         = 10 * time.Minute
	messageBackoffMin     = time.Minute
	messageBackoffMax     = time.Hour
	messageCollectEvery   = time.Hour
)

// Sync failure classes.
const (
	SyncUnsupported = "unsupported" // the peer doesn't speak message sessions
	SyncUnreachable = "unreachable"
	SyncTimeout     = "timeout"
	SyncPinMismatch = "pin_mismatch"
	SyncRefused     = "refused" // the handshake failed otherwise
	SyncBusy        = "busy"    // a session with this contact was already running
	SyncProtocol    = "protocol"
	SyncClosed      = "closed" // the peer ended the session; the wire carries no reason
	SyncStore       = "store"  // this side's own store failed
	// SyncOtherPairing: the other side holds another pairing with this
	// one (#276); a repair (/pair invite --repair) pairs them again.
	SyncOtherPairing = "other_pairing"
	SyncOther        = "other"
)

// MessageSync is what this side knows of syncing with one contact.
type MessageSync struct {
	Dials       bool
	LastAttempt time.Time
	LastSuccess time.Time
	LastFailure string
	// RelayRefusal is why the relay didn't take the last connection, "" when
	// that isn't what failed (#793).
	RelayRefusal string
	Failures     int
	NextAt       time.Time
	Live         bool // a live link is open: messages leave at once, either way
	// FailingSince is when the current run of failures began (#585).
	FailingSince time.Time

	dest   string    // the destination dialled
	destAt time.Time // its redemption's start: an older read never replaces it
	gen    uint64    // moves on with each move; fences dials from before it
	// endedGen is the contact's pairing generation when it was last
	// unpaired (#585): a contact read before that, adopted afterwards, is
	// the ended pairing's and starts nothing.
	endedGen int64
}

// messageWiring is the hub's message sessions; safe from any goroutine.
type messageWiring struct {
	mu       sync.Mutex
	busy     map[string]bool
	syncs    map[string]*MessageSync
	traffic  map[string]time.Time
	requests syncRequests    // contacts to sync soon
	pending  map[string]bool // contacts whose change the Run goroutine hasn't announced yet
	epoch    uint64          // moves on with each pairing change: dials from before read their contact again
	changed  chan struct{}   // the hub's background announcement signal, shared with pairing
	// lastControl is when each contact's last control session was admitted,
	// either role (#276); notices asks the worker for a notice pass.
	lastControl map[string]time.Time
	// owedNotice are the contacts a notice found busy: it goes out when their
	// session ends.
	owedNotice map[string]bool
	// owedRound are the contacts that get a round, or a knock, when the
	// session that claims them ends; knocks is how knocking at them goes, and
	// lastEmpty when a control session with them last carried nothing (#797).
	owedRound map[string]bool
	knocks    map[string]knockTry
	knocking  map[string]*knockCall
	lastEmpty map[string]time.Time
	calls     map[string]*controlCall // the control sessions this side is dialing
	handed    map[string]bool         // contacts whose next inbound one takes a dropped call's place
	unreached map[string]int64        // the notice last logged as without a route, by contact
	lookups   map[string]*routeLookup // looking up a contact's route for its notice
	notices   chan struct{}
	holds     string   // the holds last announced, as holdsMark writes them (#511)
	claimed   []string // room messages guests claimed, not announced yet
	rooms     bool     // a round changed this side's rooms; the Run goroutine announces it (#663)
}

// init readies the wiring with the hub's announcement signal; New calls it.
// Later calls only make sure the maps exist.
func (w *messageWiring) init(changed ...chan struct{}) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(changed) > 0 {
		w.changed = changed[0]
	}
	if w.busy == nil {
		w.busy, w.syncs, w.traffic = map[string]bool{}, map[string]*MessageSync{}, map[string]time.Time{}
		w.requests.wake, w.pending = make(chan struct{}, 1), map[string]bool{}
		w.lastControl, w.notices, w.owedNotice = map[string]time.Time{}, make(chan struct{}, 1), map[string]bool{}
		w.calls, w.handed = map[string]*controlCall{}, map[string]bool{}
		w.owedRound, w.knocks, w.lastEmpty = map[string]bool{}, map[string]knockTry{}, map[string]time.Time{}
		w.knocking = map[string]*knockCall{}
		w.unreached, w.lookups = map[string]int64{}, map[string]*routeLookup{}
	}
}

// MessagesChanged notes that a contact's messages changed durably; the Run
// goroutine announces it to the operator session. Safe from any goroutine;
// it never blocks.
func (h *Hub) MessagesChanged(contact string) {
	h.noteChange(func(w *messageWiring) { w.pending[contact] = true })
}

// noteChange records a change under the wiring's lock and wakes the Run
// goroutine to announce it; it never blocks.
func (h *Hub) noteChange(note func(*messageWiring)) {
	w := &h.msgs
	w.init()
	w.mu.Lock()
	note(w)
	w.mu.Unlock()
	select {
	case w.changed <- struct{}{}:
	default:
	}
}

// announceMessages emits one contact_messages_changed per contact noted
// since the last announcement; it runs on the Run goroutine.
func (h *Hub) announceMessages() {
	w := &h.msgs
	w.mu.Lock()
	contacts := make([]string, 0, len(w.pending))
	for c := range w.pending {
		contacts = append(contacts, c)
	}
	clear(w.pending)
	rooms, claimed := w.rooms, w.claimed
	w.rooms, w.claimed = false, nil
	w.mu.Unlock()
	slices.Sort(contacts)
	for _, c := range contacts {
		h.emit(protocol.SessionEvent{Kind: protocol.EventContactMessagesChanged, ContactKey: c})
	}
	if rooms {
		h.emit(protocol.SessionEvent{Kind: protocol.EventRoomsChanged})
	}
	slices.Sort(claimed)
	for _, id := range slices.Compact(claimed) {
		h.emit(protocol.SessionEvent{Kind: protocol.EventClaimsChanged, OperatorMessageID: id})
	}
}

// RoomsChanged notes that a round changed this side's rooms; the Run
// goroutine announces it with the contacts' changes. Safe from any
// goroutine; it never blocks.
func (h *Hub) RoomsChanged() {
	h.noteChange(func(w *messageWiring) { w.rooms = true })
}

// messagePins admits a message session only from a confirmed contact this
// side hasn't paused (#276).
func (h *Hub) messagePins(fingerprint string) bool {
	if h.paused.Load() {
		return false // paused: nobody reaches this workspace (#492)
	}
	ctx, cancel := context.WithTimeout(context.Background(), PairingGrace)
	defer cancel()
	_, err := h.admit(ctx, fingerprint)
	return err == nil
}

// claimContact claims a contact for one session, message or control; end
// releases it, recording whether anything moved.
func (h *Hub) claimContact(contact string) (end func(moved bool), ok bool) {
	w := &h.msgs
	w.init()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.busy[contact] {
		return nil, false
	}
	w.busy[contact] = true
	return func(moved bool) {
		w.mu.Lock()
		delete(w.busy, contact)
		owed := w.owedNotice[contact]
		delete(w.owedNotice, contact)
		round := w.owedRound[contact]
		delete(w.owedRound, contact)
		if moved {
			w.traffic[contact] = h.pair.cfg.Clock()
		}
		w.mu.Unlock()
		if moved {
			h.MessagesChanged(contact)
			h.importsDue()    // it may have staged messages for agents
			h.roomCopiesDue() // and freed outbox room for staged room copies (#622)
			h.consentDue()    // or held one for the operator (#293)
		}
		if owed {
			h.noticesDue()
		}
		if round {
			h.SyncMessages(contact)
		}
		h.checkHolds() // a refusal moves nothing, yet may start a hold (#511)
	}, true
}

// SyncMessages asks for a session with contact soon: after a message is
// queued, on the operator's request, or at start. Safe from any goroutine;
// it never blocks.
func (h *Hub) SyncMessages(contact string) {
	h.msgs.init()
	h.asked.set(contact, true) // before looking for a link: one that opens meanwhile finds it
	if h.wakeLive(contact) {
		return
	}
	h.msgs.requests.post(contact)
}

// MessageSyncStatus is the sync state of one contact.
func (h *Hub) MessageSyncStatus(contact string) MessageSync {
	w := &h.msgs
	w.init()
	w.mu.Lock()
	defer w.mu.Unlock()
	s := MessageSync{}
	if got := w.syncs[contact]; got != nil {
		s = *got
	}
	s.Live = h.Live(contact)
	return s
}

// dials: this side holds the contact's address, and, if both sides do,
// has the lower fingerprint.
func dials(c peer.Contact, own string) bool {
	return c.Destination != "" && (!c.Invited || own < c.IdentityKey)
}

// syncClasses name why a session failed, first match wins: this side's
// store, a deadline, the dial, then the version, identity, framing and the
// peer closing.
var syncClasses = []struct {
	class string
	match func(error) bool
}{
	{SyncStore, func(err error) bool { return errors.As(err, new(messaging.StoreError)) }},
	{SyncOtherPairing, func(err error) bool { return errors.Is(err, messaging.ErrOtherPairing) }},
	{SyncTimeout, timedOut}, // a dial that timed out is a timeout, not merely unreachable
	{SyncUnreachable, func(err error) bool { return relayRefusal(err) != "" || errors.As(err, new(errUnreachable)) }}, // on a dial, or on a link the relay ends
	{SyncUnsupported, func(err error) bool {
		return firstcontact.NoCommonProtocol(err) || errors.Is(err, messaging.ErrUnsupported)
	}},
	{SyncPinMismatch, func(err error) bool { return errors.Is(err, peer.ErrPeerMismatch) }},
	{SyncProtocol, func(err error) bool {
		return errors.Is(err, messaging.ErrProtocol) || errors.Is(err, peer.ErrPairingProtocol)
	}},
	{SyncClosed, closedByPeer},
	{SyncRefused, func(err error) bool {
		return errors.Is(err, firstcontact.ErrFirstContact) || firstcontact.RefusedCertificate(err)
	}},
}

// classifySync names why a session failed.
func classifySync(err error) string {
	for _, c := range syncClasses {
		if c.match(err) {
			return c.class
		}
	}
	return SyncOther
}

// timedOut: a deadline, of the context or of the connection.
func timedOut(err error) bool {
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout()
}

// closedByPeer: the connection ended under the session.
func closedByPeer(err error) bool {
	for _, end := range []error{io.EOF, io.ErrUnexpectedEOF, syscall.ECONNRESET, syscall.EPIPE, net.ErrClosed} {
		if errors.Is(err, end) {
			return true
		}
	}
	return false
}

// backoff is the wait after failures in a row: from a minute, doubling, up
// to an hour, with up to a fifth of jitter either way.
func backoff(failures int) time.Duration {
	wait := messageBackoffMin << min(failures-1, 6)
	wait = min(wait, messageBackoffMax)
	jitter := time.Duration(rand.Int64N(int64(wait)/5*2+1)) - wait/5
	return wait + jitter
}
