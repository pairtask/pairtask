package messaging

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// Version 3's two extra phase pairs, after the read receipts: each side's
// agent acknowledgments, answered one by one like reads, then each side's
// directory, the agents it shares, answered with End.

// sendAgentReads sends this side's pending agent acknowledgments, confirming
// each on its answer.
func (s Session) sendAgentReads(ctx context.Context, r *Result) error {
	rs, _ := s.routing()
	reads, err := rs.PendingAgentReads(ctx, s.Contact, SessionMessages)
	if err != nil {
		return err
	}
	for _, read := range reads {
		if err := s.sendAgentRead(ctx, rs, read); err != nil {
			return err
		}
		r.ReadsSent++
	}
	return s.send(EncodeEnd())
}

func (s Session) sendAgentRead(ctx context.Context, rs RoutingStore, read AgentRead) error {
	if err := s.send(EncodeAgentRead(read)); err != nil {
		return err
	}
	frame, err := s.Frames.Recv()
	if err != nil {
		return err
	}
	ack, err := DecodeAgentReadStored(frame)
	if err != nil {
		return err
	}
	if ack != read {
		return fmt.Errorf("%w: answer for another agent acknowledgment", ErrProtocol)
	}
	return rs.AgentReadConfirmed(ctx, s.Contact, read)
}

// receiveAgentReads records the peer's agent acknowledgments, answering
// each with both its ID and its agent, until its End. A well-formed read
// outside the audience is terminal, like a read for a collected message.
func (s Session) receiveAgentReads(ctx context.Context, r *Result) error {
	rs, _ := s.routing()
	for count := 0; ; count++ {
		frame, err := s.Frames.Recv()
		if err != nil {
			return err
		}
		if kind, _ := Kind(frame); kind == FrameEnd {
			return DecodeEnd(frame)
		}
		if count >= SessionMessages {
			return fmt.Errorf("%w: more agent acknowledgments than a session carries", ErrProtocol)
		}
		read, err := DecodeAgentRead(frame)
		if err != nil {
			return err
		}
		if err := s.recordAgentRead(ctx, rs, read, r); err != nil {
			return err
		}
		if err := s.send(EncodeAgentReadStored(read)); err != nil {
			return err
		}
	}
}

// A terminal response lets older senders clear an already queued read.
// Never store a false acknowledgment or log a peer-supplied ID.
func (s Session) recordAgentRead(ctx context.Context, rs RoutingStore, read AgentRead, r *Result) error {
	err := rs.PeerAgentRead(ctx, s.Contact, read, s.Now())
	switch {
	case errors.Is(err, ErrNotRecipient):
		slog.Warn("agent read dropped", "reason", "not_recipient")
		return nil
	case err == nil:
		r.ReadsStored++
		r.ReadMessages = append(r.ReadMessages, read.ID)
	}
	return err
}

// sendDirectory sends the agents this side shares with the contact; its
// End says the contact stored exactly them, which a store that keeps
// answered directories records (#305).
func (s Session) sendDirectory(ctx context.Context, r *Result) error {
	rs, _ := s.routing()
	agents, err := rs.SharedAgents(ctx, s.Contact)
	if err != nil {
		return err
	}
	if err := s.send(EncodeDirectory(agents)); err != nil {
		return err
	}
	frame, err := s.Frames.Recv()
	if err != nil {
		return err
	}
	if err := DecodeEnd(frame); err != nil {
		return err
	}
	acker, ok := rs.(DirectoryAcker)
	if !ok {
		return nil
	}
	changed, err := acker.DirectoryAcked(ctx, s.Contact, agents, s.Now())
	if err != nil {
		return storeErr(err) // nothing committed: no progress to report
	}
	r.DirectoryAcked = r.DirectoryAcked || changed
	return nil
}

// DirectoryAcker is a routing store that keeps the directory the contact
// answered.
type DirectoryAcker interface {
	DirectoryAcked(ctx context.Context, contact string, agents []string, at time.Time) (bool, error)
}

// receiveDirectory records what the contact shares, a hint, and answers.
// A directory that changed is progress (#296): this side's operator sees
// it at once, even if the answer is then lost.
func (s Session) receiveDirectory(ctx context.Context, r *Result) error {
	rs, _ := s.routing()
	frame, err := s.Frames.Recv()
	if err != nil {
		return err
	}
	agents, err := DecodeDirectory(frame)
	if err != nil {
		return err
	}
	changed, err := replaceDirectory(ctx, rs, directoryUpdate{s.Contact, agents, s.Now()})
	if err != nil {
		return err
	}
	r.DirectoryChanged = r.DirectoryChanged || changed
	return s.send(EncodeEnd())
}

// DirectoryReplacer is a routing store that says whether a directory it
// stored differs from the one before.
type DirectoryReplacer interface {
	ReplacePeerDirectory(ctx context.Context, contact string, agents []string, at time.Time) (bool, error)
}

// directoryUpdate is a contact's directory as received, and when.
type directoryUpdate struct {
	contact string
	agents  []string
	at      time.Time
}

// replaceDirectory stores the directory, and whether it changed; a store
// that can't say reports no change.
func replaceDirectory(ctx context.Context, rs RoutingStore, u directoryUpdate) (bool, error) {
	if d, ok := rs.(DirectoryReplacer); ok {
		return d.ReplacePeerDirectory(ctx, u.contact, u.agents, u.at)
	}
	return false, rs.SetPeerDirectory(ctx, u.contact, u.agents, u.at)
}

// wrapStore marks every store error of a session, keeping the routing half
// when the store has one.
func wrapStore(st Store) Store {
	if consentCapable(st) {
		os, cs := st.(OutcomeStore), st.(ConsentStore)
		wrapped := consentSessionStore{outcomeSessionStore{routingSessionStore{sessionStore{st}, os}, os}, cs}
		ss, ok := st.(SealStore)
		if !ok {
			return wrapped
		}
		return wrapSealed(st, sealSessionStore{wrapped, ss})
	}
	switch s := st.(type) {
	case OutcomeStore:
		return outcomeSessionStore{routingSessionStore{sessionStore{s}, s}, s}
	case RoutingStore:
		return routingSessionStore{sessionStore{s}, s}
	}
	return sessionStore{st}
}

// wrapSealed adds the claim and identity halves a sealing store has.
func wrapSealed(st Store, sealed sealSessionStore) Store {
	claims, ok := st.(ClaimStore)
	if !ok {
		return sealed
	}
	cs := claimSessionStore{sealed, claims}
	ps, ok := st.(PresenceStore)
	if !ok {
		return cs // names and identity ride only over presence (sealVersionFor)
	}
	pss := presenceSessionStore{cs, ps}
	ns, ok := st.(NameStore)
	if !ok {
		return pss // identity rides only over names
	}
	return wrapNamed(st, nameSessionStore{pss, ns}) // joins and identity ride only over names
}

type routingSessionStore struct {
	sessionStore
	rs RoutingStore
}

func (s routingSessionStore) PendingAgentReads(ctx context.Context, contact string, max int) ([]AgentRead, error) {
	reads, err := s.rs.PendingAgentReads(ctx, contact, max)
	return reads, storeErr(err)
}

func (s routingSessionStore) AgentReadConfirmed(ctx context.Context, contact string, r AgentRead) error {
	return storeErr(s.rs.AgentReadConfirmed(ctx, contact, r))
}

// PeerAgentRead preserves a terminal refusal separately from store failures.
func (s routingSessionStore) PeerAgentRead(ctx context.Context, contact string, r AgentRead, at time.Time) error {
	err := s.rs.PeerAgentRead(ctx, contact, r, at)
	if errors.Is(err, ErrNotRecipient) {
		return ErrNotRecipient
	}
	return storeErr(err)
}

func (s routingSessionStore) SharedAgents(ctx context.Context, contact string) ([]string, error) {
	agents, err := s.rs.SharedAgents(ctx, contact)
	return agents, storeErr(err)
}

// DirectoryAcked forwards to the store, when it keeps answered directories.
func (s routingSessionStore) DirectoryAcked(ctx context.Context, contact string, agents []string, at time.Time) (bool, error) {
	if a, ok := s.rs.(DirectoryAcker); ok {
		return a.DirectoryAcked(ctx, contact, agents, at)
	}
	return false, nil
}

// ReplacePeerDirectory is SetPeerDirectory, saying whether it changed.
func (s routingSessionStore) ReplacePeerDirectory(ctx context.Context, contact string, agents []string, at time.Time) (bool, error) {
	changed, err := replaceDirectory(ctx, s.rs, directoryUpdate{contact, agents, at})
	return changed, peerErr(err, ErrInvalid)
}

// SetPeerDirectory keeps ErrInvalid unmarked: a directory outside the rules
// is the peer's protocol error.
func (s routingSessionStore) SetPeerDirectory(ctx context.Context, contact string, agents []string, at time.Time) error {
	return peerErr(s.rs.SetPeerDirectory(ctx, contact, agents, at), ErrInvalid)
}

// peerErr is a store error, or a protocol error when it is the peer's: the
// store refused what the peer sent as kind.
func peerErr(err, kind error) error {
	if errors.Is(err, kind) {
		return fmt.Errorf("%w: %v", ErrProtocol, err)
	}
	return storeErr(err)
}
