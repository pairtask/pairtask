package messaging

import (
	"context"
	"errors"
	"fmt"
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
			return storeErr(err)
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
		refusal, err := DecodePullRefused(frame)
		if err != nil {
			return err
		}
		if refusal.Offer != p.Offer {
			return fmt.Errorf("%w: refusal of another offer", ErrProtocol)
		}
		r.PullsRefused++
		return storeErr(os.PullRefused(ctx, s.Contact, refusal, s.Now()))
	}
	c, err := DecodeChunk(frame)
	if err != nil {
		return err
	}
	if c.Offer != p.Offer || c.Offset != p.Offset || len(c.Data) > p.Length {
		return fmt.Errorf("%w: chunk for another range", ErrProtocol)
	}
	if err := os.ChunkReceived(ctx, s.Contact, c, s.Now()); err != nil {
		if errors.Is(err, ErrProtocol) {
			return err
		}
		return storeErr(err)
	}
	r.ChunksReceived++
	return nil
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
		return storeErr(err)
	}
	r.ChunksSent++
	return s.send(EncodeChunk(c))
}
