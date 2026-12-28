package main

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestDesktopFileRuleRequests(t *testing.T) {
	if err := (filesRequest{Op: "set_rule", Rule: "receive", Value: "auto"}).check(); err != nil {
		t.Error(err)
	}
	for _, r := range []filesRequest{
		{Op: "set_rule"}, {Op: "set_rule", Rule: "receive"}, {Op: "set_rule", Value: "auto"},
		{Op: "set_rule", Rule: "receive", Value: "auto", Agent: "agent"}, {Op: "list", Rule: "receive"}, {Op: "list", Value: "auto"},
	} {
		if err := r.check(); err == nil {
			t.Errorf("accepted %+v", r)
		}
	}
}

// serveFileRules answers one request as a node, and hands over the rules
// it was asked to set.
func serveFileRules(t *testing.T, ln net.Listener) <-chan protocol.FileSettingsView {
	t.Helper()
	asked := make(chan protocol.FileSettingsView, 1)
	go func() {
		defer close(asked)
		req, c, err := acceptFiles(ln)
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		asked <- settingsAsked(req.FilesRequest)
		_ = protocol.WriteFrame(c, protocol.Message{Type: protocol.TypeOperatorFilesResult, RequestID: req.RequestID, FilesResult: &protocol.FilesResult{}})
	}()
	return asked
}

// settingsAsked are the settings a request sets, none for any other.
func settingsAsked(r *protocol.FilesRequest) protocol.FileSettingsView {
	switch {
	case r.Op != protocol.FilesSetSettings, r.Settings == nil:
		return protocol.FileSettingsView{}
	}
	return *r.Settings
}

func acceptFiles(ln net.Listener) (protocol.Message, net.Conn, error) {
	var req protocol.Message
	deadline := time.Now().Add(5 * time.Second)
	if err := ln.(*net.UnixListener).SetDeadline(deadline); err != nil {
		return req, nil, err
	}
	c, err := ln.Accept()
	if err != nil {
		return req, nil, err
	}
	_ = c.SetDeadline(deadline)
	return req, c, protocol.ReadFrame(bufio.NewReader(c), &req)
}

// One request names the one rule, so a change made elsewhere at the same
// moment is never written back.
func TestDesktopFileRuleNamesOnlyItself(t *testing.T) {
	for _, tc := range []struct {
		rule, value string
		want        protocol.FileSettingsView
	}{
		{"receive", "auto", protocol.FileSettingsView{Receive: "auto"}},
		{"send", "ask", protocol.FileSettingsView{Send: "ask"}},
		{"agent_access", "verify", protocol.FileSettingsView{AgentAccess: "verify"}},
	} {
		t.Run(tc.rule, func(t *testing.T) {
			t.Chdir(t.TempDir())
			node, ln := fileTestNode(t)
			asked := serveFileRules(t, ln)
			_, err := node.do(context.Background(), filesRequest{Op: "set_rule", Rule: tc.rule, Value: tc.value})
			desktopFileOK(t, err)
			if got := <-asked; got != tc.want {
				t.Fatalf("asked for %+v, want only %+v set", got, tc.want)
			}
		})
	}
}

func TestDesktopUnknownFileRuleAsksNothing(t *testing.T) {
	node := fileNode{socket: "nobody-listens"}
	_, err := node.do(context.Background(), filesRequest{Op: "set_rule", Rule: "folder", Value: "ask"})
	if err == nil || !strings.Contains(err.Error(), "no file rule named folder") {
		t.Fatalf("err = %v, want the unknown rule named", err)
	}
}
