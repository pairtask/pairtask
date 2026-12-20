package chat

import (
	"net/url"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A generic TERM, especially over SSH, need not mean the terminal can
// handle OSC 8. The plain destination is the same in either mode.
func terminalLinks() bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	if os.Getenv("PAIRTASK_CHAT_OSC8") == "1" {
		return true // the host recognized its terminal before incus exec
	}
	switch strings.ToLower(os.Getenv("TERM_PROGRAM")) {
	case "iterm.app", "wezterm", "vscode", "ghostty":
		return true
	}
	switch os.Getenv("TERM") {
	case "xterm-kitty", "xterm-ghostty", "wezterm", "foot", "foot-extra":
		return true
	}
	vte, _ := strconv.Atoi(os.Getenv("VTE_VERSION"))
	return vte >= 5000 || os.Getenv("WT_SESSION") != ""
}

// A URL goes into a terminal control string verbatim. Admit printable URI
// bytes only and refuse controls even when encoded. Never normalize a
// destination into something different from the text the operator sees.
func terminalURL(raw string) bool {
	if !printableURL(raw) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil {
		return false
	}
	switch u.Scheme {
	case "http", "https":
		return u.Hostname() != ""
	case "mailto":
		name, domain, _ := strings.Cut(u.Opaque, "@")
		return name != "" && domain != ""
	}
	return false
}

func printableURL(raw string) bool {
	if strings.IndexFunc(raw, invalidURLRune) >= 0 {
		return false
	}
	decoded, err := url.PathUnescape(raw)
	if err != nil || !utf8.ValidString(decoded) {
		return false
	}
	return strings.IndexFunc(decoded, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func invalidURLRune(r rune) bool {
	if r < '!' || r > '~' {
		return true
	}
	return strings.ContainsRune("\\<>\"`{}|^", r)
}

// linkEnd keeps balanced path parentheses. Inside ](...) consume the
// entire destination, even if it contains invalid characters, so a
// rejected link can be shown literally without parsing links inside it.
func linkEnd(text string, labeled bool) int {
	depth := 0
	for i, r := range text {
		switch r {
		case ' ', '\t', '<', '>', '"', '`':
			if !labeled {
				return i
			}
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return len(text)
}

// linkAt handles a label or the URL itself (including inside <...>).
// A failed bracketed link or an image must stay literal as a whole.
func (p *inlineParser) linkAt(i int, body segment) int {
	switch p.src[i] {
	case '[':
		return p.labeledLink(i, body.to)
	case 'h', 'H', 'm', 'M':
		raw := p.bareTarget(i, body)
		if raw != "" && terminalURL(raw) {
			return p.appendURL(segment{i, i + len(raw)})
		}
	}
	return i
}

func (p *inlineParser) bareTarget(i int, body segment) string {
	prefix, text := p.src[body.from:i], p.src[i:body.to]
	if !linkBoundary(prefix) || !hasLinkScheme(text) {
		return ""
	}
	end := linkEnd(text, false)
	if strings.HasSuffix(prefix, "<") && strings.HasPrefix(text[end:], ">") {
		return text[:end]
	}
	raw := strings.TrimRight(text[:end], ".,;:!?")
	if strings.HasSuffix(prefix, "'") {
		return strings.TrimSuffix(raw, "'")
	}
	return raw
}

func hasLinkScheme(text string) bool {
	scheme, _, found := strings.Cut(text[:min(len(text), 7)], ":")
	if !found {
		return false
	}
	switch strings.ToLower(scheme) {
	case "http", "https", "mailto":
		return true
	}
	return false
}

func linkBoundary(prefix string) bool {
	if prefix == "" {
		return true
	}
	if strings.HasSuffix(prefix, "](") {
		return false
	}
	return strings.ContainsRune(" \t<([{\"'", rune(prefix[len(prefix)-1]))
}

func (p *inlineParser) labeledLink(i, limit int) int {
	src := p.src[:limit]
	close := strings.IndexByte(src[i+1:], ']')
	if close <= 0 {
		return i
	}
	close += i + 1
	if !strings.HasPrefix(src[close:], "](") {
		return i
	}
	start := close + 2
	end := start + linkEnd(src[start:], true)
	if !strings.HasPrefix(src[end:], ")") {
		return i
	}
	image := i > 0 && p.src[i-1] == '!'
	if image || !terminalURL(src[start:end]) {
		p.append(segment{i, end + 1})
		return end + 1
	}
	// Each byte in the rendered " <" replaces one byte of "](".
	p.append(segment{i + 1, close})
	p.plain.WriteString(" <")
	p.in.orig = append(p.in.orig, close, close+1)
	p.appendURL(segment{start, end})
	p.plain.WriteByte('>')
	p.in.orig = append(p.in.orig, end)
	return end + 1
}

// Each visual row repeats the entire OSC destination. Beyond 32 line
// widths, keep just the visible URL, even in a one-cell table column.
func (in *inline) wrapAt(width int) (wrapCursor, []string) {
	in.linkLimit = min(in.linkLimit, 32*width)
	cursor := wrapCursor{text: in.wrappingText()}
	return cursor, wrap(cursor.text, width)
}

func (p *inlineParser) appendURL(target segment) int {
	start := p.plain.Len()
	p.append(target)
	p.in.spans = append(p.in.spans, span{start: start, end: p.plain.Len(), kind: spanLink})
	return target.to
}

// Wordwrap always treats '-' as a breakpoint. Hide only a URL's hyphens
// from the line breaker, keeping byte offsets and cell widths. Rendering
// and copying still use the original characters.
func (in inline) wrappingText() string {
	var text []byte
	for _, s := range in.spans {
		if s.kind != spanLink || !strings.Contains(in.plain[s.start:s.end], "-") {
			continue
		}
		if text == nil {
			text = []byte(in.plain)
		}
		copy(text[s.start:s.end], strings.ReplaceAll(in.plain[s.start:s.end], "-", "_"))
	}
	if text == nil {
		return in.plain
	}
	return string(text)
}
