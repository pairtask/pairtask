package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/chatcmd"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Stats for the app: one request in, one answer out, as JSON, through the
// running node's operator socket. Like rooms it is no MCP tool: who writes
// to whom is the person's to see, not every agent's.

// statsAnswer is the counts, or why there are none: Code tells the app a
// count that took too long (protocol.ErrStatsTimeout) from any other error.
type statsAnswer struct {
	Stats *protocol.Stats `json:"stats,omitempty"`
	Error string          `json:"error,omitempty"`
	Code  string          `json:"code,omitempty"`
}

func (f groupsFlags) stats(in io.Reader) (statsAnswer, error) {
	want, err := readDesktopRequest[protocol.StatsRequest](in)
	if err != nil {
		return statsAnswer{}, err
	}
	if _, err := want.Resolve(); err != nil {
		return statsAnswer{}, err
	}
	dir, err := dataDir(f.dir)
	if err != nil {
		return statsAnswer{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), f.timeout)
	defer cancel()
	m := protocol.Message{Type: protocol.TypeOperatorStats, MessageID: uuid.NewString(), StatsRequest: &want}
	resp, err := chatcmd.Request(ctx, desktop.OperatorSocketPath(dir), m)
	if err != nil {
		return statsAnswer{}, err
	}
	return statsResponse(m, resp)
}

func statsResponse(m, resp protocol.Message) (statsAnswer, error) {
	if resp.Type == protocol.TypeError {
		return statsAnswer{Code: resp.Code}, errors.New(resp.Detail)
	}
	if resp.Type != protocol.TypeOperatorStatsResult || resp.MessageID != m.MessageID {
		return statsAnswer{}, errors.New("missing or unexpected stats response")
	}
	if resp.Stats == nil {
		return statsAnswer{}, errors.New("missing or unexpected stats response")
	}
	return statsAnswer{Stats: resp.Stats}, nil
}

func runStats(args []string, in io.Reader, out, stderr io.Writer) error {
	f, err := desktopCommand("stats").parse(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	answer, err := f.stats(in)
	if err != nil {
		answer.Error = err.Error()
	}
	return errors.Join(err, json.NewEncoder(out).Encode(answer))
}
