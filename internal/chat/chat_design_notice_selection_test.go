package chat_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestChatDesignDisplayNoticePreservesMouseCopyTarget(t *testing.T) {
	const first = "SELECTFIRST message start"
	const last = "SELECTLAST message end"
	for _, width := range []int{160, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			msg := chatIncoming("notice-copy-target", 7)
			msg.Payload, _ = json.Marshal(map[string]string{"text": first + "\n" + last})
			var changed []bool
			h := sidebarChatWith(t, width, &changed, []string{"builder"}, msg)
			v2Command(h, "/"+strings.Repeat("unknown", 40))
			chatEqual(t, "copy selects what the notice left visible",
				copyAcrossWrappedRows(t, h, first, last), first+"\n"+last)
		})
	}
}
