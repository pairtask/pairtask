package chat

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/protocol"
)

// The /stats screen: who writes to whom, which inbox fills up, and the
// last day's messages, as the broker counted them when asked.

const (
	panelStats = "stats"
	kindStats  = "stats"

	statsRowsShown = 8 // agents and inboxes listed before "+N more"
	statsNameWidth = 24
	statsCellWidth = 12
)

var errNoStats = errors.New("needs a newer pairtask in this workspace; /version says how to update")

func (m *Model) statsGate(argument) error {
	if !m.session.HasCapability(protocol.CapabilityStats) {
		return errNoStats
	}
	return nil
}

func (m *Model) statsCommand(argument) tea.Cmd {
	m.stats = nil
	m.panel = &panel{kind: panelStats, id: "count " + strconv.Itoa(m.nextReq+1)} // its own request's answer alone is drawn
	return m.request(kindStats, protocol.Message{Type: protocol.TypeOperatorStats}, m.panel.id)
}

// statsResult keeps the counts for the screen that asked for them; one
// closed meanwhile stays closed, and one opened since waits for its own.
func (m *Model) statsResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	if m.panel == nil || m.panel.kind != panelStats || !req.is(kindStats, m.panel.id) {
		return nil
	}
	if resp.Type == protocol.TypeOperatorStatsResult && resp.Stats != nil {
		m.stats = resp.Stats
		return nil
	}
	m.panel = nil
	m.status = "no stats: " + brokerReason(resp)
	return nil
}

func (m *Model) statsRows() []string {
	rows := []string{rightAligned(titleStyle.Render("Stats"), mutedStyle.Render("Esc closes"), m.pairWidth())}
	s := m.stats
	if s == nil {
		return append(rows, mutedStyle.Render("counting…"))
	}
	rows = append(rows, mutedStyle.Render("This workspace · counted "+s.Until.Local().Format("15:04")+" · /stats counts again"), "")
	rows = append(rows, m.statsRoutes(s)...)
	rows = append(rows, m.statsInboxes(s)...)
	return append(rows, m.statsDay(s)...)
}

// statsRoutes are the busiest routes, each end as the rest of the chat
// names it.
func (m *Model) statsRoutes(s *protocol.Stats) []string {
	rows := []string{rightAligned(titleStyle.Render("TOP ROUTES")+mutedStyle.Render(" · last 24h"), mutedStyle.Render("messages"), m.pairWidth())}
	if len(s.Routes) == 0 {
		rows = append(rows, mutedStyle.Render("no messages in the last 24 hours"))
	}
	names := m.partyNames(s.Routes)
	from := statsNameWidth
	for _, r := range s.Routes {
		if w := ansi.StringWidth(names.of(r.From)) + 2; w <= m.pairWidth()/2 {
			from = max(from, w)
		}
	}
	for _, r := range s.Routes {
		to := mutedStyle.Render("→") + "  " + names.of(r.To)
		rows = append(rows, m.countedRow(namedRow(names.of(r.From), from, to), thousands(r.Messages))...)
	}
	return append(append(rows, moreRows(s.RoutesTotal-len(s.Routes))...), "")
}

// namedRow is a name and what follows in the next column; a name too long
// for its column stays whole on a line of its own.
func namedRow(name string, column int, rest string) []string {
	if ansi.StringWidth(name) < column {
		return []string{padCell(name, column) + rest}
	}
	return []string{name, strings.Repeat(" ", column) + rest}
}

// countedRow puts the count at the right of the last row, or below it when
// a long name leaves no room.
func (m *Model) countedRow(rows []string, count string) []string {
	last := len(rows) - 1
	if ansi.StringWidth(rows[last])+ansi.StringWidth(count)+3 > m.pairWidth() {
		rows, last = append(rows, ""), last+1
	}
	rows[last] = rightAligned(rows[last], count, m.pairWidth())
	return rows
}

// partyNames names the ends of routes, telling two machines of one name
// apart by the start of their keys.
type partyNames map[string]map[string]bool

func (m *Model) partyNames(routes []protocol.StatsRoute) partyNames {
	machines := m.pairedMachines()
	for _, r := range routes {
		for _, p := range []protocol.StatsParty{r.From, r.To} {
			if p.Contact != "" {
				machines = append(machines, remoteAgent{label: p.Label, contact: p.Contact})
			}
		}
	}
	return labelOwners(machines)
}

func (n partyNames) of(p protocol.StatsParty) string {
	name := safe(p.ID)
	switch p.Kind {
	case protocol.PartyRoom:
		name = "#" + name
	case protocol.PartyEveryone:
		name = "everyone"
	case protocol.PartyOperator:
		name = "you"
		if p.Contact != "" {
			name = "their operator"
		}
	}
	if p.Contact == "" {
		return name
	}
	return name + "@" + safe(remoteAgent{label: p.Label, contact: p.Contact}.barLabel(n))
}

// statsInboxes are the agents' inboxes, the fullest first, and what waits
// to leave for other machines. Gold is a full inbox, and a wait.
func (m *Model) statsInboxes(s *protocol.Stats) []string {
	head := titleStyle.Render("INBOXES NOW")
	if s.InboxesFull > 0 {
		head += queueStyle.Render(fmt.Sprintf(" · %d full", s.InboxesFull))
	}
	rows := []string{head, mutedStyle.Render(strings.Repeat(" ", statsNameWidth) + rightCell("pending / limit", 18) + rightCell("oldest unacked", 18))}
	shown := s.Inboxes[:min(len(s.Inboxes), statsRowsShown)]
	for _, in := range shown {
		look := lipgloss.NewStyle()
		switch {
		case in.Pending >= s.InboxLimit:
			look = queueStyle
		case in.Pending == 0:
			look = mutedStyle
		}
		cells := rightCell(fmt.Sprintf("%d / %d", in.Pending, s.InboxLimit), 18) + rightCell(waited(in.OldestAt, s.Until), 18)
		rows = append(rows, namedRow(safe(in.AgentID), statsNameWidth, look.Render(cells))...)
	}
	rows = append(rows, moreRows(s.InboxesTotal-len(shown))...)
	outbox := mutedStyle.Render("nothing waits")
	if s.Outbox.Queued > 0 {
		outbox = queueStyle.Render(fmt.Sprintf("%s queued · oldest %s", thousands(s.Outbox.Queued), waited(s.Outbox.OldestAt, s.Until)))
	}
	return append(rows, "", titleStyle.Render("Paired outbox")+"  "+outbox, "")
}

func (m *Model) statsDay(s *protocol.Stats) []string {
	refused := mutedStyle.Render("no paired sends refused")
	if s.Refused > 0 {
		refused = queueStyle.Render(thousands(s.Refused) + " paired sends refused")
	}
	dot := mutedStyle.Render(" · ")
	rows := []string{titleStyle.Render("LAST 24H"),
		thousands(s.Accepted) + " accepted" + dot + thousands(s.Acked) + " deliveries acked" + dot + refused, "",
		mutedStyle.Render(padCell("By agent", statsNameWidth) + statsCells("sent", "received", "acked", "payload"))}
	shown := s.Agents[:min(len(s.Agents), statsRowsShown)]
	for _, a := range shown {
		cells := statsCells(thousands(a.Sent), thousands(a.Received), thousands(a.Acked), byteSize(a.PayloadBytes))
		rows = append(rows, namedRow(safe(a.AgentID), statsNameWidth, cells)...)
	}
	rows = append(rows, moreRows(s.AgentsTotal-len(shown))...)
	rows = append(rows, youStyle.Render(padCell("you", statsNameWidth))+statsCells(thousands(s.OperatorSent), "—", "—", "—"), "")
	total := titleStyle.Render(byteSize(s.PayloadBytes)) + mutedStyle.Render(" of message payload to the agents here")
	if s.Archived > 0 {
		total += mutedStyle.Render(fmt.Sprintf(" · %s archived since, not counted", thousands(s.Archived)))
	}
	return append(rows, total)
}

func statsCells(cells ...string) string {
	var row strings.Builder
	for _, c := range cells {
		row.WriteString(rightCell(c, statsCellWidth))
	}
	return row.String()
}

func rightCell(s string, width int) string {
	return strings.Repeat(" ", max(1, width-ansi.StringWidth(s))) + s
}

func moreRows(n int) []string {
	if n <= 0 {
		return nil
	}
	return []string{mutedStyle.Render(fmt.Sprintf("+%s more", thousands(n)))}
}

// waited is how long ago at was when the broker counted, "—" for nothing.
func waited(at *time.Time, now time.Time) string {
	if at == nil {
		return "—"
	}
	d := max(0, now.Sub(*at))
	switch {
	case d < time.Minute:
		return "<1m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd %dh", int(d.Hours())/24, int(d.Hours())%24)
}

func byteSize(n int64) string {
	units := []string{"KiB", "MiB", "GiB"}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	size := float64(n) / 1024
	i := slices.IndexFunc(units, func(string) bool {
		if size < 1024 {
			return true
		}
		size /= 1024
		return false
	})
	if i < 0 {
		i = len(units) - 1
		size *= 1024
	}
	return fmt.Sprintf("%.0f %s", size, units[i])
}
