package messaging_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// tagged is a room message with person flags p.
func tagged(p *messaging.RoomPerson, change func(*messaging.Message)) messaging.Message {
	m := messaging.Message{ID: "m", N: 1, CreatedAt: sessionAt, Text: "look", From: "builder", Room: "launch", Person: p}
	if change != nil {
		change(&m)
	}
	return m
}

func TestATagTravelsOnACopyAndOnAPostToTheHost(t *testing.T) {
	for name, m := range map[string]messaging.Message{
		"a copy for the person": tagged(&messaging.RoomPerson{To: true, Tagged: true, Gen: 3}, nil),
		"an agent's post":       tagged(&messaging.RoomPerson{Tagged: true}, nil),
		"a person's post":       tagged(&messaging.RoomPerson{Post: true, Tagged: true, Gen: 2}, func(m *messaging.Message) { m.From = "" }),
	} {
		t.Run(name, func(t *testing.T) {
			frame, err := messaging.EncodeRoom(m)
			if err != nil {
				t.Fatal(err)
			}
			got, err := messaging.DecodeRoom(frame)
			if err != nil || !reflect.DeepEqual(got.Person, m.Person) {
				t.Fatalf("decodes as %+v, %v", got.Person, err)
			}
		})
	}
}

func TestATagIsRefusedOnARelayedPost(t *testing.T) {
	author := &messaging.RoomAuthor{Contact: "sha256:" + strings.Repeat("ab", 32), Agent: "guest"}
	m := tagged(&messaging.RoomPerson{To: true, Tagged: true, Gen: 1}, func(m *messaging.Message) { m.From, m.Author = "", author })
	if _, err := messaging.EncodeRoom(m); err == nil {
		t.Fatal("a relay added a tag its author's seal says nothing of")
	}
}

// The seal covers the digest and a retry the hash: both see the tag, and a
// message without one keeps the hash it had before tags.
func TestTheDigestAndTheHashCoverTheTag(t *testing.T) {
	with := tagged(&messaging.RoomPerson{To: true, Tagged: true, Gen: 1}, nil)
	without := tagged(&messaging.RoomPerson{To: true, Gen: 1}, nil)
	if messaging.RoomDigest(with) == messaging.RoomDigest(without) {
		t.Error("the room digest doesn't cover the tag")
	}
	if with.Hash() == without.Hash() {
		t.Error("the hash doesn't cover the tag")
	}
}
