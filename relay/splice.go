package relay

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/coder/websocket"
)

func (s *Service) listen(l *leg) {
	key := slotKey{l.grant.Space, l.grant.From}
	s.mu.Lock()
	old := s.slots[key]
	s.slots[key] = l
	s.mu.Unlock()
	if old != nil {
		go old.close(4001, "replaced")
	}
	if l.write(l.ctx, control{Kind: "ready"}) != nil {
		return
	}
	for s.slotControl(l) {
	}
}
func (s *Service) slotControl(l *leg) bool {
	typ, data, err := l.conn.Read(l.ctx)
	if err != nil {
		return false
	}
	msg, err := readControl(typ, data)
	if err != nil {
		l.close(1002, "control")
		return false
	}
	switch msg.Kind {
	case "renew":
		if s.renew(l, msg) != nil {
			l.close(1008, "grant")
			return false
		}
	case "cancel":
		s.decline(l, msg.Splice)
	default:
		l.close(1002, "control")
		return false
	}
	return true
}
func (l *leg) close(code websocket.StatusCode, reason string) {
	l.conn.Close(code, reason)
	l.cancel()
}
func (s *Service) decline(l *leg, id string) {
	s.mu.Lock()
	p := s.offers[id]
	if p == nil || p.slot != l {
		s.mu.Unlock()
		return
	}
	delete(s.offers, id)
	s.mu.Unlock()
	p.dial.close(4409, "declined")
}
func (s *Service) offer(l *leg) (*offer, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	slot := s.slots[slotKey{l.grant.Space, l.grant.To}]
	if slot == nil {
		return nil, nil
	}
	p := &offer{id: hex.EncodeToString(nonce[:]), slot: slot, dial: l, joined: make(chan *leg, 1), expires: time.Now().Add(pendingTime)}
	s.offers[p.id] = p
	return p, nil
}

type frame struct {
	kind websocket.MessageType
	data []byte
}

func (l *leg) frames() <-chan frame {
	ch := make(chan frame)
	go func() {
		defer close(ch)
		for {
			typ, b, err := l.conn.Read(l.ctx)
			if err != nil {
				return
			}
			select {
			case ch <- frame{typ, b}:
			case <-l.ctx.Done():
				return
			}
		}
	}()
	return ch
}

func (s *Service) dial(l *leg) {
	p, err := s.offer(l)
	if err != nil {
		return
	}
	if p == nil {
		l.close(4404, "offline")
		return
	}
	if err := p.slot.write(l.ctx, control{Kind: "incoming", Splice: p.id, From: l.grant.From}); err != nil {
		return
	}
	s.awaitAccept(p)
}
func (s *Service) awaitAccept(p *offer) {
	l := p.dial
	input := l.frames()
	timer := time.NewTimer(time.Until(p.expires))
	defer timer.Stop()
	select {
	case <-l.ctx.Done():
		return
	case <-timer.C:
		l.close(4408, "accept timed out")
	case _, ok := <-input:
		if ok {
			l.close(1002, "data before ready")
		}
	case remote := <-p.joined:
		defer remote.cancel()
		s.bridge(l, remote, input)

	}
}
func (s *Service) accept(l *leg, id string) {
	s.mu.Lock()
	p := s.offers[id]
	if !s.matches(p, l) {
		s.mu.Unlock()
		l.close(1008, "offer")
		return
	}
	delete(s.offers, id)
	p.joined <- l
	s.mu.Unlock()
	select {
	case <-p.dial.ctx.Done():
	case <-l.ctx.Done():
	}
	p.dial.cancel()
}
func (s *Service) forward(from, to *leg, input <-chan frame) {
	for {
		select {
		case <-from.ctx.Done():
			return
		case <-to.ctx.Done():
			return
		case f, ok := <-input:
			if !ok {
				return
			}
			if !s.transfer(from, to, f) {
				return
			}

		}
	}
}
func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for l := range s.legs {
		l.cancel()
	}
}

func (s *Service) matches(p *offer, l *leg) bool {
	if p == nil || !time.Now().Before(p.expires) {
		return false
	}
	if p.slot != s.slots[slotKey{l.grant.Space, l.grant.From}] {
		return false
	}
	return p.dial.grant.From == l.grant.To && p.dial.grant.To == l.grant.From
}

func (s *Service) transfer(from, to *leg, f frame) bool {
	if f.kind == websocket.MessageBinary {
		if !from.touch() || !to.touch() {
			return false
		}
		ctx, cancel := context.WithTimeout(to.ctx, 30*time.Second)
		err := to.conn.Write(ctx, websocket.MessageBinary, f.data)
		cancel()
		if err != nil {
			return false
		}
		return true
	}
	msg, err := readControl(f.kind, f.data)
	if err != nil || msg.Kind != "renew" {
		from.close(1002, "control")
		return false
	}
	if s.renew(from, msg) != nil {
		from.close(1008, "grant")
		return false
	}
	return true
}

func (s *Service) bridge(l, remote *leg, input <-chan frame) {
	if l.write(l.ctx, control{Kind: "ready"}) != nil {
		return
	}
	if remote.write(remote.ctx, control{Kind: "ready"}) != nil {
		return
	}
	// Only publish the splice after both peers have their ready frames.
	go func() { defer l.cancel(); s.forward(remote, l, remote.frames()) }()
	s.forward(l, remote, input)
}
