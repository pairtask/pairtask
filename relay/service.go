package relay

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/pairtask/pairtask/pairbook"
)

var spliceID = regexp.MustCompile(`^[0-9a-f]{32}$`)

const protocol = "pairbook-relay.v1"
const pendingTime = 15 * time.Second
const maxData = 32 << 10
const maxControl = 8 << 10
const maxConnections = 512
const perWorkspace = 16

type Service struct {
	id         string
	verify     ed25519.PublicKey
	allowed    func(context.Context, Claims) bool
	mu         sync.Mutex
	slots      map[slotKey]*leg
	offers     map[string]*offer
	legs       map[*leg]bool
	quota      map[string]window
	admissions chan struct{}
}
type slotKey struct{ space, workspace string }
type window struct {
	start time.Time
	count int
}
type offer struct {
	id         string
	dial, slot *leg
	joined     chan *leg
	expires    time.Time
}
type leg struct {
	conn   *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc
	grant  Claims // scope and initial expiry
	mu     sync.Mutex
	until  time.Time
	active time.Time
}
type control struct {
	Kind      string `json:"kind"`
	Nonce     string `json:"nonce,omitempty"`
	Token     string `json:"token,omitempty"`
	Key       string `json:"key,omitempty"`
	Signature string `json:"signature,omitempty"`
	Splice    string `json:"splice,omitempty"`
	From      string `json:"from,omitempty"`
	Expires   int64  `json:"expires_at,omitempty"`
}

func New(id string, key ed25519.PublicKey, allowed func(context.Context, Claims) bool) (*Service, error) {
	if !pairbook.ValidRelayID(id) || len(key) != ed25519.PublicKeySize {
		return nil, errGrant
	}
	return &Service{id: id, verify: key, allowed: allowed, slots: make(map[slotKey]*leg), offers: make(map[string]*offer), legs: make(map[*leg]bool), quota: make(map[string]window), admissions: make(chan struct{}, maxConnections)}, nil
}

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/relay/listen", "/relay/dial", "/relay/accept":
	default:
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet || !s.validTarget(r) {
		http.Error(w, "invalid relay request", 400)
		return
	}
	select {
	case s.admissions <- struct{}{}:
		defer func() { <-s.admissions }()
	default:
		http.Error(w, "relay capacity", 503)
		return
	}
	s.serveSocket(w, r)
}
func (s *Service) serveSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{protocol}})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	if conn.Subprotocol() != protocol {
		conn.Close(websocket.StatusProtocolError, "subprotocol")
		return
	}
	conn.SetReadLimit(maxData)
	ctx, cancel := context.WithCancel(r.Context())
	l := &leg{conn: conn, ctx: ctx, cancel: cancel}
	defer cancel()
	if err := s.authenticate(l, r.URL.RequestURI()); err != nil {
		conn.Close(websocket.StatusPolicyViolation, "authentication")
		return
	}
	if !s.register(l) {
		conn.Close(websocket.StatusTryAgainLater, "capacity")
		return
	}
	defer s.remove(l)
	go s.watch(l)
	switch r.URL.Path {
	case "/relay/listen":
		s.listen(l)
	case "/relay/dial":
		s.dial(l)
	case "/relay/accept":
		s.accept(l, r.URL.Query().Get("splice"))
	}
}

func (s *Service) validTarget(r *http.Request) bool {
	if r.URL.Path != "/relay/accept" {
		return r.URL.RawQuery == ""
	}
	id := r.URL.Query().Get("splice")
	return spliceID.MatchString(id) && r.URL.RawQuery == "splice="+id
}

func (l *leg) write(ctx context.Context, msg control) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	deadline, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return l.conn.Write(deadline, websocket.MessageText, b)
}
func readControl(kind websocket.MessageType, b []byte) (control, error) {
	var msg control
	if kind != websocket.MessageText || len(b) > maxControl {
		return msg, errors.New("invalid control")
	}
	err := json.Unmarshal(b, &msg)
	return msg, err
}
func (s *Service) register(l *leg) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.allowRegistration(l.grant.From) {
		return false
	}
	count := 0
	for other := range s.legs {
		if other.grant.From == l.grant.From {
			count++
		}
	}
	if count >= perWorkspace {
		return false
	}
	s.legs[l] = true
	return true
}

func (s *Service) remove(l *leg) {
	s.mu.Lock()
	delete(s.legs, l)
	key := slotKey{l.grant.Space, l.grant.From}
	if s.slots[key] == l {
		delete(s.slots, key)
	}
	var orphaned []*leg
	for id, p := range s.offers {
		if p.dial == l || p.slot == l {
			delete(s.offers, id)
		}
		if p.slot == l {
			orphaned = append(orphaned, p.dial)
		}
	}
	s.mu.Unlock()
	for _, dial := range orphaned {
		go dial.close(4404, "offline")
	}
}
func (s *Service) watch(l *leg) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-l.ctx.Done():
			return
		case now := <-tick.C:
			l.mu.Lock()
			expired := !now.Before(l.until) || (l.grant.To != "listen" && now.Sub(l.active) > 15*time.Minute)
			l.mu.Unlock()
			if expired {
				l.cancel()
				return
			}
		}
	}
}
func (s *Service) renew(l *leg, msg control) error {
	g, err := Verify(msg.Token, s.id, s.verify, time.Now())
	if err != nil || !g.SameScope(l.grant) {
		return errGrant
	}
	if s.allowed != nil && !s.allowed(l.ctx, g) {
		return errGrant
	}
	l.mu.Lock()
	if !time.Now().Before(l.until) {
		l.mu.Unlock()
		return errGrant
	}
	l.until = time.Unix(g.Expires, 0).Add(Skew)
	l.mu.Unlock()
	return l.write(l.ctx, control{Kind: "renewed", Expires: g.Expires * 1000})
}

// Recheck closes local registrations whose committed policy no longer allows them.
func (s *Service) Recheck() {
	if s.allowed == nil {
		return
	}
	s.mu.Lock()
	active := make([]*leg, 0, len(s.legs))
	for l := range s.legs {
		active = append(active, l)
	}
	s.mu.Unlock()
	for _, l := range active {
		if !s.allowed(l.ctx, l.grant) {
			l.cancel()
		}
	}
}
func (l *leg) touch() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.active = time.Now()
	return l.active.Before(l.until) && l.ctx.Err() == nil
}

func (s *Service) allowRegistration(key string) bool {
	now := time.Now()
	for k, v := range s.quota {
		if now.Sub(v.start) >= time.Minute {
			delete(s.quota, k)
		}
	}
	rate := s.quota[key]
	if rate.count >= 60 {
		return false
	}
	if rate.count == 0 {
		rate.start = now
	}
	rate.count++
	s.quota[key] = rate
	return true
}
