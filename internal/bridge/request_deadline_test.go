package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestRequestDeadlineRequiresCapableBrokerAndDurableWorkspace(t *testing.T) {
	due := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	c, _ := pipeClient(t)
	c.protocolVersion = protocol.RequestDeadlineVersion - 1
	req := SendRequest{To: "worker", Workspace: "peer", ExpectedBy: &due, Text: "question"}
	_, err := c.SendMessage(context.Background(), req)
	assertErrorContains(t, err, "protocol version 35")
	m, err := req.message()
	requireNoError(t, err)
	assertEqual(t, "deadline on wire", m.ExpectedBy.Equal(due), true)
	req.NonDurable = true
	_, err = req.message()
	assertErrorContains(t, err, "durable paired request")
	req.Workspace, req.NonDurable = "", false
	_, err = req.message()
	assertErrorContains(t, err, "durable paired request")
}
