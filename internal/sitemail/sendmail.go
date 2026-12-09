// SPDX-License-Identifier: AGPL-3.0-or-later

package sitemail

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// exUsage is sendmail's exit code for a command line it does not accept.
const exUsage = 64

// sendmailTimeout bounds one call: PHP waits for it.
const sendmailTimeout = 60 * time.Second

// Dialer opens the connection to the gateway.
type Dialer func(ctx context.Context) (net.Conn, error)

// DialGateway connects to GatewaySocket.
func DialGateway(ctx context.Context) (net.Conn, error) {
	var d net.Dialer

	c, err := d.DialContext(ctx, "unix", GatewaySocket)
	if err != nil {
		return nil, fmt.Errorf("sitemail: %w", err)
	}

	return c, nil
}

// CheckSendmailArgs accepts the command lines PHP's mail() and common
// mail libraries use: -t, -i, -oi, -f/-r ADDRESS, -F NAME (also glued, as
// -fADDRESS) and recipients. Everything else (-bs, -q, -C, -O, ...) is
// refused: they would ask a mail server for things this program is not.
func CheckSendmailArgs(args []string) error {
	if err := checkArgs(args); err != nil {
		return errors.New("too many or too long arguments")
	}

	for i := 0; i < len(args); i++ {
		a := args[i]

		switch {
		case a == "--":
			for _, r := range args[i+1:] {
				if r == "" {
					return errors.New("empty recipient")
				}
			}

			return nil
		case a == "-t", a == "-i", a == "-oi":
		case a == "-f", a == "-r", a == "-F":
			if i+1 >= len(args) {
				return fmt.Errorf("%s needs a value", a)
			}

			i++
		case strings.HasPrefix(a, "-f"), strings.HasPrefix(a, "-r"), strings.HasPrefix(a, "-F"):
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("option %q is not supported", a)
		case a == "":
			return errors.New("empty recipient")
		}
	}

	return nil
}

// Sendmail is the sendmail program: it reads the message from stdin,
// hands it to the gateway and returns the exit code (0 queued, 1 refused,
// 75 try later, 64 bad command line). The reason goes to stderr, which PHP
// writes to the site's error log.
func Sendmail(ctx context.Context, args []string, stdin io.Reader, stderr io.Writer, dial Dialer) int {
	say := func(format string, a ...any) {
		fmt.Fprintf(stderr, "hostashi sendmail: "+format+"\n", a...)
	}

	if err := CheckSendmailArgs(args); err != nil {
		say("%v", err)

		return exUsage
	}

	msg, err := io.ReadAll(io.LimitReader(stdin, MaxMessage+1))
	if err != nil {
		say("cannot read the message: %v", err)

		return int(TempFail)
	}

	if len(msg) > MaxMessage {
		say("message larger than %d MiB", MaxMessage>>20)

		return int(Refused)
	}

	ctx, cancel := context.WithTimeout(ctx, sendmailTimeout)
	defer cancel()

	c, err := dial(ctx)
	if err != nil {
		say("mail is not available on this server (%v)", errors.Unwrap(err))

		return int(TempFail)
	}
	defer func() { _ = c.Close() }()

	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}

	if args == nil {
		args = []string{}
	}

	werr := WriteRequest(c, Request{Args: args}, msg)
	if werr == nil {
		if cw, ok := c.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}

	// The other side may answer and close before it read everything; its
	// answer says more than the broken pipe.
	ans, err := ReadAnswer(c)
	if err != nil {
		if werr != nil {
			err = werr
		}

		say("cannot hand over the message: %v", err)

		return int(TempFail)
	}

	if ans.Result != Accepted {
		say("%s", ans.Text)
	}

	return int(ans.Result)
}
