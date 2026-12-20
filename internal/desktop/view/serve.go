package view

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
)

// Ask is one request on the view process's input: what to show, the
// window's local settings, and the tools' answers as the window read them
// (one shape with the parity fixtures). The window launches the process;
// no agent session can reach it.
type Ask struct {
	Request
	Tools  json.RawMessage `json:"tools"`
	Errors []string        `json:"errors,omitempty"`
}

// maxLine bounds one request, all of it: the window's reads for one machine
// (its tools' answers), never a stream. A client keeps what it sends under
// it, and falls back to the web detail when its reads are larger.
const maxLine = 8 << 20

// Serve answers asks, one JSON line each, until in ends. One Session per
// process, so per window session: what it keeps never reaches another.
func Serve(in io.Reader, out io.Writer) error {
	session := &Session{}
	scan := bufio.NewScanner(in)
	scan.Buffer(make([]byte, 64<<10), maxLine)
	enc := json.NewEncoder(out)
	for scan.Scan() {
		if err := enc.Encode(answer(scan.Bytes(), session)); err != nil {
			return err
		}
	}
	return scan.Err()
}

func answer(line []byte, session *Session) Answer {
	var ask Ask
	if err := json.Unmarshal(line, &ask); err != nil {
		return Answer{Schema: Schema, Error: "view: unreadable request: " + err.Error()}
	}
	a := Answer{ID: ask.ID, Schema: Schema, Key: ask.Key}
	if ask.View != "peer" {
		a.Error = fmt.Sprintf("view: no view %q", ask.View)
		return a
	}
	in, err := DecodePeerInputs(ask.Key, ask.Tools, ask.Errors)
	if err != nil {
		a.Error = err.Error()
		return a
	}
	peer := Peer(in, ask.Local, session)
	a.Epoch = peer.Epoch()
	a.Rev = Rev(ask.Key, a.Epoch, peer)
	if ask.Since != "" && ask.Since == a.Rev {
		a.Unchanged = true
		return a
	}
	a.Peer = &peer
	return a
}
