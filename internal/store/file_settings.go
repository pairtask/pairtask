package store

import (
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

// SetFileSettings keeps f as the node's settings.
func (p *PeerMessages) SetFileSettings(ctx context.Context, f FileSettings) error {
	if !f.Valid() {
		return fmt.Errorf("%w: %+v", ErrInvalidFileSettings, f)
	}
	_, err := p.db.ExecContext(ctx, `INSERT INTO file_settings (id, receive, send, agent_access, at) VALUES (1, ?1, ?2, ?3, ?4)
ON CONFLICT (id) DO UPDATE SET receive = ?1, send = ?2, agent_access = ?3, at = ?4`,
		f.Receive, f.Send, f.AgentAccess, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}
