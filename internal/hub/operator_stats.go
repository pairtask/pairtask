package hub

import (
	"context"
	"fmt"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// statsBudget bounds the counting: messages wait while the broker counts,
// so a workspace too busy to count in time gets no stats, not a stall.
const statsBudget = time.Second

// operatorStats answers what went through this broker in the last day and
// what waits now. It reads only, and is audited like any operator read.
func (h *Hub) operatorStats(ctx context.Context, _ map[string]*Client, req operatorRequest) protocol.Message {
	id := req.msg.MessageID
	read, cancel := context.WithTimeout(ctx, statsBudget)
	defer cancel()
	stats, err := h.store.Stats(read, h.authority.now())
	if read.Err() != nil && ctx.Err() == nil {
		rerr := &routingError{protocol.ErrInternal, "too many messages in the last 24 hours to count quickly"}
		h.auditRejected(ctx, "stats", req, rerr)
		return rerr.frame(id)
	}
	if err != nil {
		rerr := h.inboxError("stats", err)
		h.auditRejected(ctx, "stats", req, rerr)
		return rerr.frame(id)
	}
	audit := store.OperatorAudit{Action: "stats", PrincipalUID: req.uid, MessageID: id, Result: store.AuditAccepted, Detail: fmt.Sprintf("accepted=%d", stats.Accepted)}
	if _, err := h.store.RecordOperatorAudit(ctx, audit); err != nil {
		h.log.Error("operator read audit failed; stats not returned", "action", "stats", "error", err)
		return (&routingError{protocol.ErrInternal, "operator audit unavailable"}).frame(id)
	}
	return protocol.Message{Type: protocol.TypeOperatorStatsResult, MessageID: id, Stats: &stats}
}
