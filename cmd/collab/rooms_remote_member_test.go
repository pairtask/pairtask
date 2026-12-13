package main

import (
	"bytes"
	"context"
	"testing"
)

// #622: a room member of a paired workspace, named by --workspace or as
// AGENT@WORKSPACE; --local keeps an ID with @ local.
func TestRoomsCLIRemoteMemberForms(t *testing.T) {
	for _, tc := range []struct {
		name             string
		flags            []string
		agent            string
		wantAgent, wantW string
	}{
		{"qualified", nil, "worker@studio", "worker", "studio"},
		{"last at", nil, "a@b@studio", "a@b", "studio"},
		{"workspace flag", []string{"--workspace", "studio"}, "worker@x", "worker@x", "studio"},
		{"local flag", []string{"--local"}, "worker@x", "worker@x", ""},
		{"plain", nil, "worker", "worker", ""},
		{"trailing at", nil, "worker@", "worker@", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, requests := roomCLISocket(t, roomCLIResponse())
			args := append([]string{"operator", "room", "add", "--socket", path}, tc.flags...)
			args = append(args, "project", tc.agent)
			var out, stderr bytes.Buffer
			assertStatusEqual(t, "room CLI: "+stderr.String(), run(context.Background(), args, &out, &stderr), 0)
			req := roomCLIRequest(t, requests)
			assertStatusEqual(t, "agent", roomCLIString(req, "agent_id"), tc.wantAgent)
			assertStatusEqual(t, "workspace", roomCLIString(req, "workspace"), tc.wantW)
		})
	}
}

func TestRoomsCLIRemoteMemberFlagMisuse(t *testing.T) {
	for name, args := range map[string][]string{
		"both flags":   {"add", "--workspace", "studio", "--local", "project", "worker"},
		"on create":    {"create", "--workspace", "studio", "project"},
		"local on del": {"delete", "--local", "project"},
	} {
		t.Run(name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			full := append([]string{"operator", "room"}, args...)
			assertStatusEqual(t, "usage error", run(context.Background(), full, &out, &stderr), 2)
		})
	}
}
