package main

import (
	"bufio"
	"context"
	"net"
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

// serveFileRules answers n requests as a node that keeps now, and hands
// over the rules it was asked to set.
func serveFileRules(t *testing.T, ln net.Listener, now protocol.FileSettingsView, n int) <-chan *protocol.FileSettingsView {
	t.Helper()
	set := make(chan *protocol.FileSettingsView, n)
	go func() {
		defer close(set)
		for range n {
			req, c, err := acceptFiles(ln)
			if err != nil {
				t.Error(err)
				return
			}
			if s := req.FilesRequest.Settings; s != nil {
				now = *s
				set <- s
			}
			_ = protocol.WriteFrame(c, protocol.Message{Type: protocol.TypeOperatorFilesResult, RequestID: req.RequestID, FilesResult: &protocol.FilesResult{Settings: now}})
			c.Close()
		}
	}()
	return set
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

func TestDesktopFileRuleKeepsTheOthers(t *testing.T) {
	t.Chdir(t.TempDir())
	for rule, want := range map[string]protocol.FileSettingsView{
		"receive":      {Receive: "ask", Send: "others", AgentAccess: "verify"},
		"send":         {Receive: "auto", Send: "ask", AgentAccess: "verify"},
		"agent_access": {Receive: "auto", Send: "others", AgentAccess: "ask"},
	} {
		t.Run(rule, func(t *testing.T) {
			t.Chdir(t.TempDir())
			node, ln := fileTestNode(t)
			set := serveFileRules(t, ln, protocol.FileSettingsView{Receive: "auto", Send: "others", AgentAccess: "verify"}, 2)
			answer, err := node.do(context.Background(), filesRequest{Op: "set_rule", Rule: rule, Value: "ask"})
			desktopFileOK(t, err)
			if got := <-set; got == nil || *got != want || answer.Settings != want {
				t.Fatalf("set %+v, answered %+v, want %+v", got, answer.Settings, want)
			}
		})
	}
}

func TestDesktopUnknownFileRuleSetsNothing(t *testing.T) {
	t.Chdir(t.TempDir())
	node, ln := fileTestNode(t)
	set := serveFileRules(t, ln, protocol.FileSettingsView{Receive: "ask", Send: "ask", AgentAccess: "release"}, 1)
	if _, err := node.do(context.Background(), filesRequest{Op: "set_rule", Rule: "folder", Value: "ask"}); err == nil {
		t.Fatal("accepted a rule that doesn't exist")
	}
	if got := <-set; got != nil {
		t.Fatalf("set %+v", got)
	}
}
