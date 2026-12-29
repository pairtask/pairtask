package chat

import (
	"context"
	"errors"
	"github.com/charmbracelet/colorprofile"
	"io"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Bounds limit what the chat keeps and asks for at once.
type Bounds struct {
	Intents        int
	InFlight       int
	ReceiptBatch   int
	CatchupPages   int
	CatchupEntries int
	Entries        int
	Bytes          int
	// ResolveChange looks up a change's current base and head on this
	// operator's machine, for a review asked of a paired workspace's agent
	// (#297); nil when this chat can't, and --pin is needed.
	ResolveChange ResolveFunc
	// CheckPins checks explicit pins against the change, after the request
	// is sent (#304): advice for its card, never a reason not to send; nil
	// when this chat can't.
	CheckPins PinCheckFunc
}

// PinCheckFunc is what a check of pinned revisions found, nothing when all
// is as pinned.
type PinCheckFunc func(ctx context.Context, target protocol.ReviewTarget, pins protocol.Revisions) []protocol.ReviewAdvisory

// ResolveFunc is a change's current base and head, as full commit IDs.
type ResolveFunc func(ctx context.Context, target protocol.ReviewTarget) (protocol.Revisions, error)

// sized: any bound is set; none set means the defaults.
func (b Bounds) sized() bool {
	return b.Intents|b.InFlight|b.ReceiptBatch|b.CatchupPages|b.CatchupEntries|b.Entries|b.Bytes != 0
}

// DefaultBounds are the contract defaults.
func DefaultBounds() Bounds {
	return Bounds{Intents: 1, InFlight: 4, ReceiptBatch: 32, CatchupPages: 8, CatchupEntries: 256, Entries: 1024, Bytes: 32 << 20}
}

// BackoffPolicy bounds reconnect delays: Base doubles up to Max, and resets
// once a connection stayed healthy for Healthy.
type BackoffPolicy struct {
	Base, Max, Healthy time.Duration
}

func defaultBackoff() BackoffPolicy {
	return BackoffPolicy{Base: 500 * time.Millisecond, Max: 30 * time.Second, Healthy: time.Minute}
}

// Options configure a chat model.
type Options struct {
	// Release describes the installed chat binary, independent of the host's update report.
	Release ReleaseNotes
	Dial    Dialer
	Bounds  Bounds
	Now     func() time.Time
	Backoff BackoffPolicy
	// Seal signs an operator_send with the operator's own key (#115); nil
	// sends unsigned.
	Seal func(protocol.Message) string
	// SpaceAction runs a team space tab's commands (#500); nil offers none.
	SpaceAction SpaceAction
	// Files moves files shared with paired machines (#640); nil offers no
	// /file.
	Files FileTransfer
	// FilesApart: the chat runs in a container of its own, whose disk isn't
	// the person's machine's nor the agents' (#721), so /file send says so.
	FilesApart bool
	// Sidebar starts the chat with the conversations in a sidebar instead
	// of the tab bar, on a terminal wide enough for it; SidebarChanged
	// hears Ctrl+B turning it off or on, to keep the choice.
	Sidebar        bool
	SidebarChanged func(bool)
	// SidebarWidth starts the sidebar at this width (0: the default), and
	// SidebarWidthChanged keeps a width the divider was dragged to.
	SidebarWidth        int
	SidebarWidthChanged func(int)
	// Start is the room the chat opens at; the zero value opens as always.
	Start StartRoom
}

// Connection states.
const (
	Connecting   = "connecting"
	Connected    = "connected"
	Reconnecting = "reconnecting"
	OwnerBusy    = "owner_busy"
	Stopped      = "stopped"
	Closed       = "closed"
)

// Messages produced by the model's own commands.
type (
	DialedMsg struct {
		Gen       uint64
		Session   protocol.SessionInfo
		Err       error
		transport Transport
	}
	FrameMsg struct {
		Gen   uint64
		Frame protocol.Message
	}
	ClosedMsg struct {
		Gen uint64
		Err error
	}
	SentMsg struct {
		Gen       uint64
		RequestID string
		Err       error
	}
	RetryMsg struct {
		Gen uint64
	}
	receiptRetryMsg struct {
		Gen uint64
	}
)

// Model is the chat's Bubble Tea model.
type Model struct {
	askedBackground bool // the terminal was asked for its background colour once
	opts            Options

	conn      string
	gen       uint64
	transport Transport
	session   protocol.SessionInfo
	epoch     string
	revision  uint64
	baseline  bool
	failures  int
	healthyAt time.Time
	exitCode  int
	quitArmed bool
	fatal     string
	ctx       context.Context       // cancelled on quit, ending any connection attempt
	files     *protocol.FilesResult // most recent list, shared by the panel and picker
	fileWatch fileWatch
	cancel    context.CancelFunc

	nextReq int
	pending map[string]pendingRequest
	outbox  []protocol.Message

	timeline
	inbox     inboxState
	history   historyState
	send      sendState
	agents    agentView
	statuses  statusView
	reviewSig reviewSignal  // pending reviews in the footer (#286)
	cards     actionCards   // what the operator just did, where it was done (#305)
	mono      bool          // the terminal shows no colour, as its profile says (#298)
	links     bool          // render OSC 8 destinations on a supported terminal
	lookup    remoteLookup  // a change looked up for a paired workspace's review (#297)
	sections  reviewPending // /reviews' paged sections (#286)
	claims    claimView
	rooms     []protocol.RoomInfo // rooms and members, from the snapshot (bounded)
	// roomPicks are the paired machines the /rooms picker meant by each
	// @agent@label it offered (#643), so a choice sent later still means
	// that machine, or is refused if the label moved.
	roomPicks map[string]string
	roomsCut  bool                               // the snapshot left rooms out
	stats     *protocol.Stats                    // /stats, as last counted
	hosted    map[string]protocol.HostedRoomList // hosted rooms for this person and local agents (#663, #713)
	pairing   pairingView                        // the last /pair snapshot, never its code
	discovery discoveryView                      // the last /pair find snapshot (#284)
	reviews   reviewState                        // review requests (#201): the last list and a request in flight
	spaceTabs spaceTabsState
	// spaceAction is the space tab's one running command (#500).
	spaceAction spaceActionState
	contacts    contactState               // messages with paired workspaces (#210)
	spaceSends  map[string]*spaceSendState // the sends of each space tab's draft, by space (#557)
	holds       map[string]contactHolds    // each contact's held messages, either way, as last read (#511)
	waits       map[string]string          // each contact whose messages from here waited too long, by the oldest's time, once said (#437)
	waitDue     time.Time                  // when the next wait reaches waitTold, if a timer is armed for it
	nextWait    time.Time                  // when the earliest wait not yet said reaches waitTold, as last read
	unpair      unpairState                // an unpair's card and its one request (#276)

	compose   composer
	conv      conversations
	recalling *recall // Up in an empty draft walks sent messages back in
	panel     *panel
	consent   *consentPrompt // the held-request preview, while open (#293)
	// consentOpening is the read a /pair consent is waiting for; Esc clears
	// it, so a late answer opens nothing.
	consentOpening string
	consentGather  []protocol.ConsentView // a contact's held requests read so far for its list
	held           consentHeld            // held requests by contact, for Needs you and /pair status
	view           viewport
	cutoff         uint64 // /clear: rows with seq <= cutoff are hidden
	find           string // the last /find query
	found          uint64 // seq of the last /find match
	keyboard       bool
	status         string
	notice         notice                 // the status as the conversation shows it, with when it came (§5)
	infoAt         time.Time              // when /info was asked, for its first row
	filesAt        [2]int                 // the footer's F2 Files cells, for a click
	update         *protocol.UpdateNotice // the host's last update report (#78), nil when none
	bulk           *bulkAck               // a running /ack all or /ack from
	bulkSeq        int                    // numbers bulk runs for their request tokens
	usageDirty     bool                   // an inbox change since the last usage read
	usage          *protocol.InboxStatus  // the last inbox status read, for the header
	width          int                    // the conversation's width: the terminal's, less the sidebar
	termWidth      int                    // the terminal's width
	sidebar        bool                   // the conversations are wanted in a sidebar (Ctrl+B)
	names          *slotBook              // the agents' name colours (name_slots.go)
	plainNames     bool                   // 16 colours or fewer (NO_COLOR too): names stay ink
	waiting        waitingState           // the rooms that wait for you
	startOpened    bool                   // Options.Start was opened, or said to be gone
	navWidth       int                    // the sidebar's width as dragged; 0 for the default
	navRollup      bool                   // the sidebar's "N not connected" is open (§2)
	sideRows       []sideAction           // what each sidebar row does on a click, as last drawn
	sideItems      []navItem              // the Go to item on each sidebar row, as last drawn
	goTo           *goTo                  // Go to while open (§3), nil otherwise
	goToAt         []sidebarLine          // Go to's rows over the messages, as last drawn, for a click
	dragging       bool                   // the divider is being dragged
	sel            *selection             // the conversation text being selected, while the button is down
	height         int
}

type pendingRequest struct {
	kind  string
	ids   []string
	page  protocol.PageRequest
	epoch string            // the broker epoch the request was made in
	line  *memberLineResult // the /rooms add or remove line it is part of, else nil
}

// New builds a chat model; it connects when the program starts.
func New(opts Options) *Model {
	applyTheme(darkPalette) // a new chat starts dark until its terminal says otherwise (§1)
	if !opts.Bounds.sized() {
		resolve, check := opts.Bounds.ResolveChange, opts.Bounds.CheckPins
		opts.Bounds = DefaultBounds()
		opts.Bounds.ResolveChange, opts.Bounds.CheckPins = resolve, check
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Backoff == (BackoffPolicy{}) {
		opts.Backoff = defaultBackoff()
	}
	m := &Model{opts: opts, conn: Connecting, pending: map[string]pendingRequest{}, width: 100, height: 30}
	m.sidebar = opts.Sidebar
	m.navWidth = opts.SidebarWidth
	m.ctx, m.cancel = context.WithCancel(context.Background())
	m.timeline = newTimeline()
	m.inbox.queuedAcks = map[string]*queuedAck{}
	m.inbox.quiet = map[string]bool{}
	m.compose = newComposer()
	m.conv.saved = map[viewKey]*view{}
	m.spaceSends = map[string]*spaceSendState{}
	m.conv.hidden = map[viewKey]bool{}
	m.conv.forgot = map[viewKey]bool{}
	m.view.following = true
	m.resize(tea.WindowSizeMsg{Width: m.width, Height: m.height})
	return m
}

func (m *Model) Init() tea.Cmd {
	return m.dial()
}

// ExitCode is 1 when the chat could not open a session at startup.
func (m *Model) ExitCode() int { return m.exitCode }

func (m *Model) dial() tea.Cmd {
	m.gen++
	gen, dial, ctx := m.gen, m.opts.Dial, m.ctx
	return func() tea.Msg {
		t, info, err := dial(ctx)
		return DialedMsg{Gen: gen, Session: info, Err: err, transport: t}
	}
}

func listen(gen uint64, t Transport) tea.Cmd {
	return func() tea.Msg {
		frame, ok := <-t.Incoming()
		if !ok {
			return ClosedMsg{Gen: gen, Err: transportErr(t)}
		}
		return FrameMsg{Gen: gen, Frame: frame}
	}
}

// request records the request before its command writes it. Beyond the
// in-flight bound, requests wait in the outbox.
func (m *Model) request(kind string, msg protocol.Message, ids ...string) tea.Cmd {
	if m.transport == nil {
		return nil
	}
	m.nextReq++
	msg.RequestID = "q" + strconv.Itoa(m.nextReq)
	req := pendingRequest{kind: kind, ids: ids, epoch: m.epoch}
	if msg.PageRequest != nil {
		req.page = *msg.PageRequest
	}
	m.pending[msg.RequestID] = req
	if m.inFlight() > m.opts.Bounds.InFlight {
		m.outbox = append(m.outbox, msg)
		return nil
	}
	return m.write(msg)
}

// ready reports a connected session with a loaded baseline.
func (m *Model) ready() bool {
	return m.transport != nil && m.baseline
}

// requested reports whether a request of kind for id is in flight or queued.
func (m *Model) requested(kind, id string) bool {
	for _, req := range m.pending {
		if req.is(kind, id) {
			return true
		}
	}
	return false
}

func (r pendingRequest) is(kind, id string) bool {
	if r.kind != kind || len(r.ids) == 0 {
		return false
	}
	return r.ids[0] == id
}

func (m *Model) inFlight() int {
	return len(m.pending) - len(m.outbox)
}

func (m *Model) write(msg protocol.Message) tea.Cmd {
	gen, t := m.gen, m.transport
	return func() tea.Msg {
		id, err := t.Request(msg)
		return SentMsg{Gen: gen, RequestID: id, Err: err}
	}
}

// release frees a finished request's slot and writes the next queued one.
func (m *Model) release(id string) (pendingRequest, tea.Cmd) {
	req, ok := m.pending[id]
	if !ok {
		return pendingRequest{}, nil
	}
	delete(m.pending, id)
	if len(m.outbox) == 0 {
		return req, nil
	}
	next := m.outbox[0]
	m.outbox = m.outbox[1:]
	return req, m.write(next)
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd, ok := m.connectionUpdate(msg)
	if !ok && !m.unpairInput(msg) {
		cmd = m.terminalUpdate(msg)
	}
	m.checkUnpairCard()
	m.openedRelease()
	return m, tea.Batch(cmd, m.contactFollowUp(), m.spaceRosterFollowUp(), m.spaceThreadsFollowUp(), m.waitingFollowUp())
}

// connectionUpdate handles broker connection messages.
func (m *Model) connectionUpdate(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case DialedMsg:
		return m.dialed(msg), true
	case FrameMsg:
		return m.frame(msg), true
	case ClosedMsg:
		return m.closed(msg.Gen, msg.Err), true
	case SentMsg:
		return m.sent(msg), true
	case RetryMsg:
		return m.retry(msg), true
	case receiptRetryMsg:
		return m.retryReceipts(msg), true
	case discoveryRefreshMsg:
		return m.refreshDiscovery(), true
	}
	return m.tickUpdate(msg)
}

// tickUpdate handles the chat's own timers.
func (m *Model) tickUpdate(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case statusTick:
		return m.onStatusTick(), true
	case SpaceTabsTick:
		return m.onSpaceTabsTick(msg), true
	case connectionCheckTick:
		return m.onCheckTick(msg), true
	case SpaceActionDone:
		return m.onSpaceActionDone(msg), true
	case ReviewBlinkMsg:
		return m.onReviewBlink(), true
	case remoteLookupMsg:
		return m.lookupDone(msg), true
	case pinCheckedMsg:
		return m.pinsChecked(msg), true
	}
	return m.contactTickUpdate(msg)
}

// contactTickUpdate handles the paired workspaces' timers.
func (m *Model) contactTickUpdate(msg tea.Msg) (tea.Cmd, bool) {
	if tick, ok := msg.(retrySchedule); ok {
		return m.readRetrySchedule(tick), true
	}
	if c, ok := msg.(waitCheck); ok {
		return m.onWaitCheck(c), true
	}
	return nil, false
}

// terminalUpdate handles input and terminal messages.
func (m *Model) terminalUpdate(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg)
		if !m.askedBackground {
			m.askedBackground = true
			return tea.RequestBackgroundColor // the palette follows the terminal's background (§1)
		}
	case tea.KeyboardEnhancementsMsg:
		m.keyboard = msg.SupportsKeyDisambiguation()
	case tea.ColorProfileMsg:
		m.mono = msg.Profile <= colorprofile.ASCII
		if plain := msg.Profile <= colorprofile.ANSI; plain != m.plainNames {
			m.plainNames = plain
			m.dropRenderCaches() // headers drawn with the other profile's names
		}
		m.links = !m.mono && terminalLinks()
	case tea.BackgroundColorMsg:
		m.themeUpdate(msg)
	case tea.PasteMsg:
		if m.goTo != nil { // Go to takes what is pasted while it is open (§3)
			m.goTo.text, m.goTo.sel, m.goTo.offset = m.goTo.text+strings.Join(strings.Fields(msg.Content), " "), 0, 0
			return nil
		}
		return m.paste(msg)
	case tea.MouseMsg:
		return m.mouse(msg)
	case tea.KeyPressMsg:
		return m.key(msg)
	case diagramSavedMsg:
		m.diagramSaved(msg)
	default:
		return m.fileUpdate(msg)
	}
	return nil
}

func (m *Model) dialed(msg DialedMsg) tea.Cmd {
	if msg.Gen != m.gen {
		closeTransport(msg.transport)
		return nil
	}
	if msg.Err != nil {
		return m.dialFailed(msg.Err)
	}
	m.transport, m.session, m.conn = msg.transport, msg.Session, Connected
	m.closeConsent() // a request shown on another connection is stale here
	m.healthyAt = m.opts.Now()
	if msg.Session.Epoch != m.epoch {
		m.newEpoch(msg.Session.Epoch)
	}
	m.status = ""
	return tea.Batch(listen(m.gen, m.transport), m.resync())
}

func (m *Model) dialFailed(err error) tea.Cmd {
	var busy *OwnerBusyError
	if asOwnerBusy(err, &busy) {
		return m.ownerBusy(busy)
	}
	// Before any session existed, a failure ends the chat with its reason.
	if m.session.SessionID == "" {
		m.fatal = err.Error()
		m.exitCode = 1
		m.conn = Closed
		return tea.Quit
	}
	return m.scheduleRetry(err)
}

// ownerBusy exits at startup; on reconnect it stops retrying and waits for
// an explicit retry or quit.
func (m *Model) ownerBusy(busy *OwnerBusyError) tea.Cmd {
	m.conn = OwnerBusy
	m.status = busy.Error()
	if m.session.SessionID == "" {
		m.exitCode = 1
		m.fatal = busy.Error() + "; close that chat and try again"
		return tea.Quit
	}
	m.status += "; ctrl+r retries, ctrl+q quits"
	return nil
}

func (m *Model) closed(gen uint64, err error) tea.Cmd {
	if gen != m.gen || m.conn == Closed {
		return nil
	}
	closeTransport(m.transport)
	m.cancelLookup()  // what it was for may be gone when the link is back
	m.cards.readGen++ // reads in flight are lost; the next baseline reads again
	m.cancelPinChecks()
	m.askedDetailLost()
	m.transport, m.baseline = nil, false
	m.pending, m.outbox = map[string]pendingRequest{}, nil
	m.inbox.disconnected()
	m.history.disconnected()
	m.send.disconnected()
	m.reviewsDisconnected()
	m.contactsDisconnected()
	m.bulkDisconnected()
	m.dropPairingCode()
	m.dropSpaceAction() // a space result, a /leave preview and late outcomes end with the link
	if isMalformed(err) {
		return m.stop(err)
	}
	if m.opts.Now().Sub(m.healthyAt) >= m.opts.Backoff.Healthy {
		m.failures = 0
	}
	return m.scheduleRetry(err)
}

// stop reports a malformed broker frame; retrying wouldn't fix it, so the
// chat waits for an explicit retry or quit.
func (m *Model) stop(err error) tea.Cmd {
	m.conn = Stopped
	m.status = "disconnected: " + err.Error() + "; ctrl+r retries, ctrl+q quits"
	return nil
}

func (m *Model) scheduleRetry(err error) tea.Cmd {
	m.conn = Reconnecting
	m.failures++
	delay := m.opts.Backoff.Base << min(m.failures-1, 16)
	delay = min(delay, m.opts.Backoff.Max)
	m.status = "disconnected; reconnecting in " + delay.String()
	if err != nil {
		m.status += " (" + err.Error() + ")"
	}
	gen := m.gen
	return tea.Tick(delay, func(time.Time) tea.Msg { return RetryMsg{Gen: gen} })
}

func (m *Model) retry(msg RetryMsg) tea.Cmd {
	if msg.Gen != m.gen || m.conn != Reconnecting {
		return nil
	}
	return m.dial()
}

func (m *Model) sent(msg SentMsg) tea.Cmd {
	if msg.Gen != m.gen || msg.Err == nil {
		return nil
	}
	// A failed write means the connection is gone; the listener reports it.
	closeTransport(m.transport)
	return nil
}

// newEpoch clears revision comparisons and suspends queued acknowledgments.
func (m *Model) newEpoch(epoch string) {
	if m.epoch != "" {
		m.inbox.suspendAll("broker restarted")
	}
	m.epoch, m.revision = epoch, 0
	m.pairing = pairingView{} // a restarted broker dropped the invitation
	m.resetSpaceTabs()
	m.resetSequenceState()
}

// resetSequenceState drops what refers to the old epoch's sequence space in
// every conversation: /clear cutoffs and /find cursors.
func (m *Model) resetSequenceState() {
	m.cutoff, m.found = 0, 0
	for _, v := range m.conv.saved {
		v.cutoff, v.found = 0, 0
	}
}

// resync installs a new baseline: snapshot first, then inbox and history.
func (m *Model) resync() tea.Cmd {
	m.baseline = false
	m.invalidateConsent() // a choice never outlives the view it was made on
	return m.request(kindSnapshot, protocol.Message{Type: protocol.TypeOperatorSnapshot})
}

func (m *Model) quit() tea.Cmd {
	if m.send.unresolved() && !m.quitArmed {
		m.quitArmed = true
		m.status = "send " + strconv.Quote(m.send.intent.ID) + " has an unknown outcome; this chat can't resolve it after exit (collab operator history shows accepted messages). ctrl+q again quits"
		return nil
	}
	m.conn = Closed
	m.cancel()
	closeTransport(m.transport)
	return tea.Quit
}

func closeTransport(t Transport) {
	if t != nil {
		t.Close()
	}
}

func asOwnerBusy(err error, target **OwnerBusyError) bool {
	return errors.As(err, target)
}

// Run starts the chat program on a terminal and returns the final model.
func Run(ctx context.Context, opts Options, input io.Reader, output io.Writer) (*Model, error) {
	m := New(opts)
	// The caller owns SIGINT/SIGTERM through ctx. Bubble Tea's own handler would
	// race it and can block forever sending to a loop that already exited,
	// before the terminal is restored. Resize handling is separate and stays.
	_, err := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(input), tea.WithOutput(output),
		tea.WithoutSignalHandler()).Run()
	m.cancel()
	closeTransport(m.transport)
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		err = nil
	}
	return m, err
}
