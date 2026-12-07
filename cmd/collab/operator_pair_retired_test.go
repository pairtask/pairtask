package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestRetiredRedemptionNeverClaimsSuccess(t *testing.T) {
	at := time.Now()
	join := protocol.PairingJoinView{OperationID: "old-join", State: "awaiting_acceptance", RetiredAt: &at}
	var out, diagnostic bytes.Buffer
	if got := reportRedeem(&out, &diagnostic, false, join); got == 0 {
		t.Fatal("retired join reported successful redemption")
	}
	if !strings.Contains(out.String(), "retired") || !strings.Contains(diagnostic.String(), "history is kept") {
		t.Fatalf("retirement not visible: %s / %s", out.String(), diagnostic.String())
	}
}

func TestRetiredSettlementNeverClaimsConfirmation(t *testing.T) {
	at := time.Now()
	join := protocol.PairingJoinView{OperationID: "old-join", State: "contact", RetiredAt: &at, DecisionConfirmedAt: &at}
	var out, diagnostic bytes.Buffer
	if code := reportSettled(&out, &diagnostic, false, join); code == 0 {
		t.Fatal("retired settlement claimed success")
	}
	if !strings.Contains(out.String(), "retired") || strings.Contains(out.String(), "confirmed") {
		t.Fatalf("retired settlement output: %s", out.String())
	}
}
