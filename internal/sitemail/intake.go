// SPDX-License-Identifier: AGPL-3.0-or-later

package sitemail

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"sync"
	"time"
)

// Handler decides about one message of a site user.
type Handler func(ctx context.Context, user string, args []string, msg []byte) Answer

// TurnedOff is the handler while no site may send.
func TurnedOff(context.Context, string, []string, []byte) Answer {
	return Answer{Result: Refused, Text: "sending email is turned off for this site"}
}

// maxIntake bounds the connections the panel serves at once; the gateway
// socket bounds them too (MaxConnections).
const maxIntake = 32

// ListenIntake opens the panel's intake socket at path, readable and
// writable for the panel's own user only. A socket left by an earlier
// run is removed.
func ListenIntake(ctx context.Context, path string) (net.Listener, error) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("sitemail: %w", err)
	}

	ln, err := (&net.ListenConfig{}).Listen(ctx, "unix", path)
	if err != nil {
		return nil, fmt.Errorf("sitemail: %w", err)
	}

	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()

		return nil, fmt.Errorf("sitemail: %w", err)
	}

	return ln, nil
}

// ServeIntake answers the gateway's requests on ln until ctx ends.
func ServeIntake(ctx context.Context, ln net.Listener, h Handler, log *slog.Logger) error {
	go func() {
		<-ctx.Done()

		_ = ln.Close()
	}()

	sem := make(chan struct{}, maxIntake)

	var wg sync.WaitGroup
	defer wg.Wait()

	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}

			return fmt.Errorf("sitemail: %w", err)
		}

		sem <- struct{}{}

		wg.Add(1)

		go func() {
			defer func() { <-sem; wg.Done() }()
			defer func() { _ = c.Close() }()

			if err := serveIntake(ctx, c, h); err != nil {
				log.WarnContext(ctx, "site mail: intake", "err", err)
			}
		}()
	}
}

func serveIntake(ctx context.Context, c net.Conn, h Handler) error {
	_ = c.SetDeadline(time.Now().Add(gatewayTimeout))

	req, msg, err := ReadRequest(c)
	if err != nil {
		_ = WriteAnswer(c, Answer{Result: Refused, Text: "malformed request"})

		return err
	}

	if req.User == "" {
		return WriteAnswer(c, Answer{Result: Refused, Text: "no user"})
	}

	return WriteAnswer(c, h(ctx, req.User, req.Args, msg))
}
