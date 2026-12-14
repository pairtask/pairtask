package main

import (
	"context"
	"fmt"
	"os"

	"github.com/pairtask/pairtask/internal/groupcmd"
)

// Group rooms (#628): `pairtask space groups|host|unhost|ask|withdraw|
// admit|decline`. The commands themselves are internal/groupcmd, shared
// with the chat on a Mac; here they get the space the person named. They
// are deprecated (#643): the chat's /rooms took their place. They still
// run, and say so on stderr, so their output stays as it was.

func init() {
	for _, verb := range groupcmd.Verbs() {
		pairbookCommands[verb] = groupCommand(verb)
	}
}

func groupCommand(verb string) pairbookCommand {
	return func(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
		pin, err := s.pin(ctx, a.space)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(os.Stderr, "pairtask space %s is deprecated: in the chat, use /rooms %s\n", verb, groupcmd.RoomsWord(verb))
		return groupcmd.Run(ctx, verb, groupcmd.Session{Call: s.space, Space: pin.Space, Words: a.words})
	}
}
