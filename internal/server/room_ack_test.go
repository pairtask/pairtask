//go:build linux

package server

import (
	"encoding/json"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// roomAckFixture: pending operator rows in room alpha (two), room beta and
// the Square, interleaved, all received.
func roomAckFixture(t *testing.T) (*operatorFixture, uint64) {
	t.Helper()
	f := roomFixture(t)
	alpha, _ := roomPeer(f, "alpha-one", 9)
	beta, _ := roomPeer(f, "beta-one", 9)
	roomRecipients(t, roomSend(alpha, roomScope("alpha-1", "alpha")), "operator")
	roomRecipients(t, roomSend(beta, roomScope("beta-1", "beta")), "operator")
	operatorEqual(t, "square accepted", roomSend(alpha, roomMessage("square-1", "*")).text("stage"), "accepted")
	roomRecipients(t, roomSend(alpha, roomScope("alpha-2", "alpha")), "operator")
	inboxReceived(f, "alpha-1", "beta-1", "square-1", "alpha-2")
	var upper uint64
	operatorNoError(t, f.db.QueryRow("SELECT MAX(seq) FROM messages").Scan(&upper))
	return f, upper
}

func roomAckStatus(f *operatorFixture) protocol.InboxStatus {
	f.t.Helper()
	var status protocol.InboxStatus
	operatorNoError(f.t, json.Unmarshal(managementCall(f, "operator_inbox_status", nil)["inbox"], &status))
	return status
}

func TestRoomAckCountsEachRoomAndAcknowledgesOnlyThatRoom(t *testing.T) {
	f, upper := roomAckFixture(t)
	status := roomAckStatus(f)
	operatorEqual(t, "whole inbox pending", status.Unacknowledged, 4)
	operatorEqual(t, "two rooms listed, the Square not", len(status.Rooms), 2)
	operatorEqual(t, "alpha first", status.Rooms[0].Room, "alpha")
	operatorEqual(t, "alpha pending", status.Rooms[0].Unacknowledged, 2)
	operatorEqual(t, "beta pending", status.Rooms[1].Unacknowledged, 1)
	sel := map[string]any{"ack_selection": map[string]any{"room": "alpha", "after_seq": status.Rooms[0].OldestUnacknowledgedSeq - 1, "upper_seq": upper, "limit": 1}}
	first, receipts := managementAck(f, sel)
	operatorEqual(t, "one alpha row per page", first.Acknowledged, 1)
	operatorEqual(t, "first page is alpha-1", receipts[0].MessageID, "alpha-1")
	operatorEqual(t, "more alpha rows", first.More, true)
	retry, _ := managementAck(f, sel)
	operatorEqual(t, "retrying the page changes nothing", retry.Already, 1)
	sel["ack_selection"].(map[string]any)["after_seq"] = first.Next
	last, receipts := managementAck(f, sel)
	operatorEqual(t, "second page is alpha-2", receipts[0].MessageID, "alpha-2")
	operatorEqual(t, "room run ends", last.More, false)
	for id, want := range map[string]bool{"alpha-1": true, "alpha-2": true, "beta-1": false, "square-1": false} {
		operatorEqual(t, id+" acknowledged", managementAcknowledged(f, id), want)
	}
	after := roomAckStatus(f)
	operatorEqual(t, "beta and the Square stay pending", after.Unacknowledged, 2)
	operatorEqual(t, "only beta listed now", len(after.Rooms), 1)
}

func TestRoomAckRefusesTheSquareAndBadNames(t *testing.T) {
	f, upper := roomAckFixture(t)
	for _, room := range []string{"square", "Alpha", "a b"} {
		r := managementCall(f, "operator_ack_many", map[string]any{"ack_selection": map[string]any{"room": room, "upper_seq": upper}})
		operatorEqual(t, room+" refused", r.text("code"), protocol.ErrMalformedFrame)
	}
	operatorEqual(t, "nothing acknowledged", roomAckStatus(f).Unacknowledged, 4)
}
