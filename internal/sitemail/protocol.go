// SPDX-License-Identifier: AGPL-3.0-or-later

// Package sitemail carries PHP's mail() from a site to the panel
// (ADR-0097). Three small pieces talk over Unix sockets:
//
//   - the sendmail program (/usr/lib/hostashi/sendmail, sendmail_path of
//     every PHP version) runs as the site user, reads the message and hands
//     it to the gateway socket;
//   - the gateway (hostashi-mail@.service, one process per connection, user
//     hostashi) learns the site user from the kernel (SO_PEERCRED) and
//     passes user and message to the panel's intake socket, which only the
//     user hostashi can reach;
//   - the panel decides (switch, limits, sender) and hands the message to
//     Postfix on loopback.
//
// The panel itself cannot read the site's uid: it runs with PrivateUsers,
// where every other user appears as nobody. The gateway has no network, no
// database and no secret; it only names the caller.
//
// Each hop is one request per connection: a JSON header line, the message,
// then the writer closes its side; the answer is one line.
package sitemail

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Paths of the sockets and the program.
const (
	// GatewaySocket is where the sendmail program connects; systemd owns it
	// (hostashi-mail.socket), mode 0666.
	GatewaySocket = "/run/hostashi-mail/mail.sock"
	// IntakeSocket is the panel's socket for the gateway, in the panel's
	// own directory (0700), so only the user hostashi reaches it.
	IntakeSocket = "/var/lib/hostashi/mail-in.sock"
	// Program is the sendmail program, a link to the hostashi binary that
	// runs as the sendmail program when started under this name.
	Program = "/usr/lib/hostashi/sendmail"
)

// Limits of a request (ADR-0097).
const (
	// MaxMessage is the largest message accepted, headers included.
	MaxMessage = 10 << 20
	// maxHeader bounds the JSON header line.
	maxHeader = 64 << 10
	// maxArgs bounds the command line the sendmail program passes on.
	maxArgs = 64
	// maxArg bounds one argument.
	maxArg = 1024
)

// Request is the header line of a hop.
type Request struct {
	// Args are the sendmail program's arguments, as PHP passed them.
	Args []string `json:"args"`
	// User is the site user the gateway learned from the kernel; empty
	// from the sendmail program, which the gateway never trusts with it.
	User string `json:"user,omitempty"`
}

// Result of a request, as the sendmail program's exit code shows it.
type Result int

// Results; the numbers are the exit codes of the sendmail program
// (sysexits.h, as Postfix's sendmail uses them).
const (
	// Accepted: the message is queued.
	Accepted Result = 0
	// Refused: the message will never be sent as it is (mail off for the
	// site, a malformed message, a bad recipient).
	Refused Result = 1
	// TempFail: try again later (a limit, Postfix not running).
	TempFail Result = 75
)

// Answer is the one line that ends a hop.
type Answer struct {
	Result Result
	// Text says why, for the site's PHP error log; it never holds a secret.
	Text string
}

// ErrProtocol is a request or answer that does not follow the protocol.
var ErrProtocol = errors.New("sitemail: protocol error")

// WriteRequest sends the header line and the message.
func WriteRequest(w io.Writer, req Request, msg []byte) error {
	b, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("sitemail: %w", err)
	}

	b = append(b, '\n')
	if _, err := w.Write(b); err != nil {
		return fmt.Errorf("sitemail: %w", err)
	}

	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("sitemail: %w", err)
	}

	return nil
}

// ReadRequest reads the header line and the message, checking every limit.
func ReadRequest(r io.Reader) (Request, []byte, error) {
	br := bufio.NewReaderSize(io.LimitReader(r, maxHeader+MaxMessage+1), 64<<10)

	line, err := readLine(br, maxHeader)
	if err != nil {
		return Request{}, nil, err
	}

	var req Request

	dec := json.NewDecoder(strings.NewReader(line))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&req); err != nil {
		return Request{}, nil, fmt.Errorf("%w: header: %w", ErrProtocol, err)
	}

	if err := checkArgs(req.Args); err != nil {
		return Request{}, nil, err
	}

	msg, err := io.ReadAll(io.LimitReader(br, MaxMessage+1))
	if err != nil {
		return Request{}, nil, fmt.Errorf("sitemail: %w", err)
	}

	if len(msg) > MaxMessage {
		return Request{}, nil, fmt.Errorf("%w: message larger than %d bytes", ErrProtocol, MaxMessage)
	}

	return req, msg, nil
}

func checkArgs(args []string) error {
	if len(args) > maxArgs {
		return fmt.Errorf("%w: %d arguments", ErrProtocol, len(args))
	}

	for _, a := range args {
		if len(a) > maxArg || strings.ContainsAny(a, "\x00\r\n") {
			return fmt.Errorf("%w: bad argument", ErrProtocol)
		}
	}

	return nil
}

// WriteAnswer sends the answer line.
func WriteAnswer(w io.Writer, a Answer) error {
	text := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}

		return r
	}, a.Text)
	if len(text) > 400 {
		text = text[:400]
	}

	_, err := fmt.Fprintf(w, "%d %s\n", a.Result, text)
	if err != nil {
		return fmt.Errorf("sitemail: %w", err)
	}

	return nil
}

// ReadAnswer reads the answer line.
func ReadAnswer(r io.Reader) (Answer, error) {
	line, err := readLine(bufio.NewReader(io.LimitReader(r, 1024)), 1024)
	if err != nil {
		return Answer{}, err
	}

	code, text, _ := strings.Cut(line, " ")

	switch code {
	case "0":
		return Answer{Result: Accepted, Text: text}, nil
	case "1":
		return Answer{Result: Refused, Text: text}, nil
	case "75":
		return Answer{Result: TempFail, Text: text}, nil
	}

	return Answer{}, fmt.Errorf("%w: answer %q", ErrProtocol, code)
}

func readLine(br *bufio.Reader, limit int) (string, error) {
	var b strings.Builder

	for {
		chunk, err := br.ReadSlice('\n')
		if b.Len()+len(chunk) > limit {
			return "", fmt.Errorf("%w: line longer than %d bytes", ErrProtocol, limit)
		}

		b.Write(chunk)

		if err == nil {
			return strings.TrimSuffix(b.String(), "\n"), nil
		}

		if !errors.Is(err, bufio.ErrBufferFull) {
			return "", fmt.Errorf("%w: %w", ErrProtocol, err)
		}
	}
}
