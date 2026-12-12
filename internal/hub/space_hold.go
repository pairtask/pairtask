package hub

import "context"

// holdNow brings contact's hold up to date before a control session, so
// the peer learns of one that began since the last reconcile (#608).
// A contact no space made, or one that can't be read, is left as it is.
func (h *Hub) holdNow(ctx context.Context, contact string) {
	held, act := h.holdWanted(ctx, contact)
	if !act {
		return
	}
	if _, err := h.spaceHoldLocked(ctx, contact, held); err != nil {
		h.log.Warn("space hold", "contact", contact, "err", err)
	}
}

// holdWanted is whether contact's spaces hold it now, and act is false
// when that isn't for a hold to say: a contact no space made, one that
// can't be read, or one neither granted nor held, the reconcile's to
// retire.
func (h *Hub) holdWanted(ctx context.Context, contact string) (held, act bool) {
	fenced, err := h.spaceFenced(ctx, contact)
	if err != nil || !fenced {
		return false, err == nil && h.spaceMade(ctx, contact)
	}
	_, held, err = h.spaceHeld(ctx, contact)
	return held, err == nil && held
}

// spaceMade: a space made contact's pairing.
func (h *Hub) spaceMade(ctx context.Context, contact string) bool {
	if h.store == nil {
		return false
	}
	managed, err := h.store.SpaceManagedContact(ctx, contact)
	return err == nil && managed
}

// spaceHoldLocked is spaceHold under the contacts lock, which installs,
// activations and retirements also take.
func (h *Hub) spaceHoldLocked(ctx context.Context, contact string, held bool) (bool, error) {
	h.authority.contactsMu.Lock()
	defer h.authority.contactsMu.Unlock()
	return h.spaceHold(ctx, contact, held)
}
