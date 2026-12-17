package messaging

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// The pulls phase (#640), last in a session at OfferVersion: the dialer
// pulls first, then the other side, each at most RoundChunks chunks, one
// pull then its answer, then End. It comes after every other phase, so a
// file never holds a message, a receipt or a room back.

// offers is the session's offer store, when the agreed version carries
// pulls and the store keeps offers.
func (s Session) offers() (OfferStore, bool) {
	if s.Version < OfferVersion {
		return nil, false
	}
	o, ok := s.Store.(OfferStore)
	return o, ok && o.KeepsOffers()
}

// sendPulls pulls the contact's offers this side is fetching, a chunk at
// a time from each one's durable offset, and keeps what comes back.
func (s Session) sendPulls(ctx context.Context, r *Result) error {
	os, _ := s.offers()
	for range RoundChunks {
		pulls, err := os.PendingPulls(ctx, s.Contact, 1, s.Now())
		if err != nil {
			return err
		}
		if len(pulls) == 0 {
			break
		}
		if err := s.pull(ctx, os, pulls[0], r); err != nil {
			return err
		}
	}
	return s.send(EncodeEnd())
}

// pull sends one pull and keeps its answer: a chunk of exactly the range
// asked for, or a refusal of that offer.
func (s Session) pull(ctx context.Context, os OfferStore, p Pull, r *Result) error {
	if err := s.send(EncodePull(p)); err != nil {
		return err
	}
	frame, err := s.Frames.Recv()
	if err != nil {
		return err
	}
	if kind, _ := Kind(frame); kind == FramePullRefused {
		return s.refused(ctx, os, p, frame, r)
	}
	c, err := DecodeChunk(frame)
	if err != nil {
		return err
	}
	if !p.answeredBy(c) {
		return fmt.Errorf("%w: chunk for another range", ErrProtocol)
	}
	if err := os.ChunkReceived(ctx, s.Contact, c, s.Now()); err != nil {
		return err
	}
	r.ChunksReceived++
	return nil
}

// refused keeps the contact's refusal of pull p.
func (s Session) refused(ctx context.Context, os OfferStore, p Pull, frame []byte, r *Result) error {
	refusal, err := DecodePullRefused(frame)
	if err != nil {
		return err
	}
	if refusal.Offer != p.Offer {
		return fmt.Errorf("%w: refusal of another offer", ErrProtocol)
	}
	r.PullsRefused++
	return os.PullRefused(ctx, s.Contact, refusal, s.Now())
}

// answeredBy: c is of p's offer, at its offset, within its length.
func (p Pull) answeredBy(c Chunk) bool {
	if c.Offer != p.Offer {
		return false
	}
	return c.Offset == p.Offset && len(c.Data) <= p.Length
}

// servePulls answers the contact's pulls until its End: each with a chunk
// of an offer made to this contact, or a refusal.
func (s Session) servePulls(ctx context.Context, r *Result) error {
	os, _ := s.offers()
	for served := 0; ; served++ {
		frame, err := s.Frames.Recv()
		if err != nil {
			return err
		}
		if kind, _ := Kind(frame); kind == FrameEnd {
			return DecodeEnd(frame)
		}
		p, err := DecodePull(frame)
		if err != nil {
			return err
		}
		if served >= RoundChunks {
			return fmt.Errorf("%w: more pulls than a round carries", ErrProtocol)
		}
		if err := s.answerPull(ctx, os, p, r); err != nil {
			return err
		}
	}
}

func (s Session) answerPull(ctx context.Context, os OfferStore, p Pull, r *Result) error {
	c, err := os.ServePull(ctx, s.Contact, p, s.Now())
	for _, refusal := range []struct {
		err    error
		reason string
	}{{ErrOfferGone, ReasonOfferGone}, {ErrOfferRange, ReasonOfferRange}, {ErrOfferBusy, ReasonOfferBusy}} {
		if errors.Is(err, refusal.err) {
			return s.send(EncodePullRefused(PullRefusal{Offer: p.Offer, Reason: refusal.reason}))
		}
	}
	if err != nil {
		return err
	}
	r.ChunksSent++
	return s.send(EncodeChunk(c))
}

// offerHalf is a session store's offers, when its store keeps them; every
// failure is marked as the store's, except a chunk that breaks the
// protocol.
type offerHalf struct{ os OfferStore }

func (h offerHalf) KeepsOffers() bool { return h.os != nil && h.os.KeepsOffers() }

func (h offerHalf) PendingPulls(ctx context.Context, contact string, max int, now time.Time) ([]Pull, error) {
	out, err := h.os.PendingPulls(ctx, contact, max, now)
	return out, storeErr(err)
}

func (h offerHalf) ChunkReceived(ctx context.Context, contact string, c Chunk, now time.Time) error {
	return peerErr(h.os.ChunkReceived(ctx, contact, c, now), ErrProtocol)
}

func (h offerHalf) PullRefused(ctx context.Context, contact string, r PullRefusal, now time.Time) error {
	return storeErr(h.os.PullRefused(ctx, contact, r, now))
}

// pullRefusals are a served pull's answers that refuse it.
var pullRefusals = []error{ErrOfferGone, ErrOfferRange, ErrOfferBusy}

// pullAnswer: err is a refusal to answer with.
func pullAnswer(err error) bool {
	return slices.ContainsFunc(pullRefusals, func(e error) bool { return errors.Is(err, e) })
}

// ServePull keeps the refusals unmarked: they are answers, not failures.
func (h offerHalf) ServePull(ctx context.Context, contact string, p Pull, now time.Time) (Chunk, error) {
	c, err := h.os.ServePull(ctx, contact, p, now)
	if pullAnswer(err) {
		return c, err
	}
	return c, storeErr(err)
}
