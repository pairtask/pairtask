package main

import (
	"bytes"
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/filexfer"
)

func TestFilesCLIReportsBrokerRefusals(t *testing.T) {
	for _, verb := range []string{"save", "offer"} {
		c := filesCommand{verb: verb}
		var stderr bytes.Buffer
		err := c.brokerRefusal(&filexfer.BrokerError{Code: "rejected", Detail: "not allowed\nnext"}, &stderr)
		want := "files " + verb + " rejected: \"rejected\": \"not allowed\\nnext\"\n"
		if !errors.Is(err, errReported) || stderr.String() != want {
			t.Errorf("%s: %q, %v", verb, stderr.String(), err)
		}
		stderr.Reset()
		local := errors.New("local file error")
		if err := c.brokerRefusal(local, &stderr); !errors.Is(err, local) || stderr.Len() != 0 {
			t.Errorf("local error: %v, %q", err, stderr.String())
		}
	}
}
