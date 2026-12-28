package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// File sharing settings (#640). Each node keeps its own three; a contact
// never sets them. Receive is what this side fetches without asking, Send
// when an agent's file waits for the operator before it is offered, and
// AgentAccess when an intended agent may read a verified file.

const fileSettingsSchema = `
CREATE TABLE IF NOT EXISTS file_settings (
    id           INTEGER PRIMARY KEY CHECK (id = 1),
    receive      TEXT NOT NULL,
    send         TEXT NOT NULL,
    agent_access TEXT NOT NULL,
    at           TEXT NOT NULL
);
`

// Receive modes.
const (
	ReceiveAsk  = "ask"  // the operator approves each file before it is fetched
	ReceiveAuto = "auto" // fetched without asking, except an executable
	ReceiveFull = "full" // executables too
)

// Send modes, for files an agent offers; the operator's own never wait.
const (
	SendAsk    = "ask"    // every file
	SendOthers = "others" // only to another person's machine
	SendNever  = "never"
)

// Agent access modes.
const (
	AccessRelease = "release" // only once the operator releases it to the agent
	AccessVerify  = "verify"  // the intended agents once it is verified
)

// FileSettings are this node's file sharing settings.
type FileSettings struct {
	Receive     string `json:"receive"`
	Send        string `json:"send"`
	AgentAccess string `json:"agent_access"`
}

// DefaultFileSettings ask on both sides and keep files from agents until
// released.
var DefaultFileSettings = FileSettings{Receive: ReceiveAsk, Send: SendAsk, AgentAccess: AccessRelease}

// ErrInvalidFileSettings is a setting outside its modes.
var ErrInvalidFileSettings = errors.New("file settings: unknown mode")

// Valid reports each setting one of its modes.
func (f FileSettings) Valid() bool {
	return oneOf(f.Receive, ReceiveAsk, ReceiveAuto, ReceiveFull) &&
		oneOf(f.Send, SendAsk, SendOthers, SendNever) &&
		oneOf(f.AgentAccess, AccessRelease, AccessVerify)
}

func oneOf(v string, modes ...string) bool {
	for _, m := range modes {
		if v == m {
			return true
		}
	}
	return false
}

// FileSettings are the node's settings, the defaults until set.
func (p *PeerMessages) FileSettings(ctx context.Context) (FileSettings, error) {
	return fileSettings(ctx, p.db)
}

func fileSettings(ctx context.Context, q rowQuerier) (FileSettings, error) {
	var f FileSettings
	err := q.QueryRowContext(ctx, `SELECT receive, send, agent_access FROM file_settings WHERE id = 1`).Scan(&f.Receive, &f.Send, &f.AgentAccess)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultFileSettings, nil
	}
	return f, err
}

// SetFileSettings changes the settings f names; an empty one stays as it
// is. It is one statement, so of two changes at once neither brings back
// what the other replaced.
func (p *PeerMessages) SetFileSettings(ctx context.Context, f FileSettings) error {
	first := f.over(DefaultFileSettings) // what a node without settings gets
	if !first.Valid() {
		return fmt.Errorf("%w: %+v", ErrInvalidFileSettings, f)
	}
	_, err := p.db.ExecContext(ctx, `INSERT INTO file_settings (id, receive, send, agent_access, at) VALUES (1, ?1, ?2, ?3, ?4)
ON CONFLICT (id) DO UPDATE SET at = ?4, receive = COALESCE(NULLIF(?5, ''), receive), send = COALESCE(NULLIF(?6, ''), send),
    agent_access = COALESCE(NULLIF(?7, ''), agent_access)`,
		first.Receive, first.Send, first.AgentAccess, time.Now().UTC().Format(time.RFC3339Nano), f.Receive, f.Send, f.AgentAccess)
	return err
}

// over is f with base's modes where f names none.
func (f FileSettings) over(base FileSettings) FileSettings {
	return FileSettings{Receive: cmp.Or(f.Receive, base.Receive), Send: cmp.Or(f.Send, base.Send), AgentAccess: cmp.Or(f.AgentAccess, base.AgentAccess)}
}
