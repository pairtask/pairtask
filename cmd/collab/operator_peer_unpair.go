package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Unpairing a contact (#276) from the CLI: the exact full key, repeated
// with --confirm, and the pairing epoch the operator saw, from --epoch or
// else from the snapshot read just before. A prefix or a name never
// unpairs anything. An unpair ends the direct pairing alone; block (#507)
// takes the same arguments and also refuses the workspace in every space,
// until allow lifts it.

// splitOps go only to a broker that splits unpair from block (#507). An
// unpair is one of them: an older broker's unpair also blocks the
// workspace in every space, which this command no longer promises, so it
// is never sent there.
var splitOps = map[string]bool{protocol.ContactOpUnpair: true, protocol.ContactOpBlock: true, protocol.ContactOpAllow: true}

// endsPairing are the operations that end a pairing: unpair and block.
var endsPairing = map[string]bool{protocol.ContactOpUnpair: true, protocol.ContactOpBlock: true}

// unpairFlags are what only unpair takes.
type unpairFlags struct {
	confirm  string
	epoch    int64
	epochSet bool
}

// register adds --confirm and --epoch to the verb's flags.
func (u *unpairFlags) register(flags *flag.FlagSet) {
	flags.StringVar(&u.confirm, "confirm", "", "unpair, block: the contact's full identity key again, exactly")
	flags.Func("epoch", "unpair, block: the pairing epoch shown (default: the current one, read first)", u.setEpoch)
}

// setEpoch takes --epoch: a pairing epoch, 1 or more.
func (u *unpairFlags) setEpoch(value string) error {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n <= 0 {
		return errors.New("--epoch is a pairing epoch: 1 or more")
	}
	u.epoch, u.epochSet = n, true
	return nil
}

// apply checks unpair's arguments and puts them on the request: CONTACT
// is the full key, --confirm repeats it exactly. Other verbs take none.
func (u *unpairFlags) apply(contact string, req *protocol.Message) error {
	if !endsPairing[req.ContactOp] {
		return u.unused(contact, req.ContactOp)
	}
	if peer.ValidIdentityKey(contact) != nil {
		return fmt.Errorf("peer %s: CONTACT must be the full identity key, never a prefix or a name", req.ContactOp)
	}
	if u.confirm != contact {
		return fmt.Errorf("peer %s: --confirm must repeat the full identity key exactly", req.ContactOp)
	}
	req.ContactConfirm, req.ContactEpoch = u.confirm, u.epoch
	return nil
}

// unused refuses unpair's flags on another verb; allow names the full key
// too, since it reaches a workspace that is no longer paired.
func (u *unpairFlags) unused(contact, op string) error {
	if u.confirm != "" || u.epochSet {
		return errors.New("--confirm and --epoch are only for peer unpair and block")
	}
	if op == protocol.ContactOpAllow && peer.ValidIdentityKey(contact) != nil {
		return errors.New("peer allow: CONTACT must be the full identity key, never a prefix or a name")
	}
	return nil
}

// unpairServed: an unpair goes only to a broker that serves it; an older
// one is refused here, before anything is sent.
func unpairServed(req protocol.Message, snapshot *protocol.PairingSnapshot, stderr io.Writer) bool {
	if req.ContactOp == protocol.ContactOpUnpair && !snapshot.UnpairAvailable {
		fmt.Fprintln(stderr, "operator peer unpair: this broker can't unpair a workspace; upgrade it; nothing sent")
		return false
	}
	if splitOps[req.ContactOp] && !snapshot.BlockAvailable {
		fmt.Fprintf(stderr, "operator peer %s: this broker is from before unpair and block were split: its unpair also blocks the workspace in every team space, and only pairing again lifts that. Upgrade the broker; nothing sent\n", req.ContactOp)
		return false
	}
	return true
}

// unpairEpoch fills an unpair's epoch, when none was given, from the
// snapshot just read; a contact listed without one is refused.
func unpairEpoch(req *protocol.Message, snapshot *protocol.PairingSnapshot, stderr io.Writer) bool {
	if !endsPairing[req.ContactOp] || req.ContactEpoch > 0 {
		return true
	}
	for _, c := range snapshot.Contacts {
		if c.IdentityKey == req.ContactKey && c.PairingEpoch > 0 {
			req.ContactEpoch = c.PairingEpoch
			return true
		}
	}
	fmt.Fprintf(stderr, "operator peer %s: the broker listed no pairing epoch for it; pass --epoch; nothing sent\n", req.ContactOp)
	return false
}

// writeContactUnpair says what the unpair did, and under which epoch.
func writeContactUnpair(w io.Writer, resp protocol.Message) {
	u := resp.ContactUnpaired
	if u == nil {
		return
	}
	if resp.ContactOp == protocol.ContactOpBlock {
		fmt.Fprintf(w, "Blocked %s (epoch %d): unpaired, and refused in every team space until `pairtask operator peer allow`. History kept here.\n", resp.ContactKey, u.Epoch)
		return
	}
	if !u.Changed {
		fmt.Fprintf(w, "Already unpaired %s (epoch %d); nothing changed\n", resp.ContactKey, u.Epoch)
		return
	}
	fmt.Fprintf(w, "Unpaired %s, epoch %d: the direct pairing ended and its history is kept here. A team space you share can reconnect it automatically, which can take a few minutes; `pairtask operator peer block` refuses it there too.\n", resp.ContactKey, u.Epoch)
}

// writeContactAllow says what the allow did.
func writeContactAllow(w io.Writer, resp protocol.Message) {
	a := resp.ContactAllowed
	if a == nil {
		return
	}
	if !a.Lifted {
		fmt.Fprintf(w, "%s wasn't blocked; nothing changed\n", resp.ContactKey)
		return
	}
	fmt.Fprintf(w, "Allowed %s. A shared team space can reconnect it automatically, which can take a few minutes. Nothing was paired directly.\n", resp.ContactKey)
}
