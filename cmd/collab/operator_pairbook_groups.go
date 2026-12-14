package main

import (
	"context"

	"github.com/pairtask/pairtask/internal/groupcmd"
)

// Group rooms (#628): `pairtask space groups|host|unhost|ask|withdraw|
// admit|decline`. The commands themselves are internal/groupcmd, shared
// with the chat on a Mac; here they get the space the person named.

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
		return groupcmd.Run(ctx, verb, groupcmd.Session{Call: s.space, Space: pin.Space, Words: a.words})
	}
}
