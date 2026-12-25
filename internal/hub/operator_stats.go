package hub

import (
	"context"
	"fmt"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// operatorStats answers what went through this broker in the last day and
// what waits now. It reads only, and is audited like any operator read.
func (h *Hub) operatorStats(ctx context.Context, _ map[string]*Client, req operatorRequest) protocol.Message {
	id := req.msg.MessageID
	stats, err := h.store.Stats(ctx, h.authority.now())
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
