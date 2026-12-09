// SPDX-License-Identifier: AGPL-3.0-or-later

package sitemail

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"strconv"
	"syscall"
	"time"
)

// gatewayTimeout bounds one connection of the gateway.
const gatewayTimeout = 60 * time.Second

// LookupUser names the user with the given uid.
type LookupUser func(uid uint32) (string, error)

// SystemUser reads the name from the system's user database (/etc/passwd,
// root-owned).
func SystemUser(uid uint32) (string, error) {
	u, err := user.LookupId(strconv.FormatUint(uint64(uid), 10))
	if err != nil {
		return "", fmt.Errorf("sitemail: %w", err)
	}

	return u.Username, nil
}

// DialIntake connects to the panel's IntakeSocket.
func DialIntake(ctx context.Context) (net.Conn, error) {
	var d net.Dialer

	c, err := d.DialContext(ctx, "unix", IntakeSocket)
	if err != nil {
		return nil, fmt.Errorf("sitemail: %w", err)
	}

	return c, nil
}

// PeerUID is the uid of the process on the other end of c, as the kernel
// reports it.
func PeerUID(c *net.UnixConn) (uint32, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return 0, fmt.Errorf("sitemail: %w", err)
	}

	var (
		cred *syscall.Ucred
		serr error
	)

	if err := raw.Control(func(fd uintptr) {
		cred, serr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil {
		return 0, fmt.Errorf("sitemail: %w", err)
	}

	if serr != nil {
		return 0, fmt.Errorf("sitemail: SO_PEERCRED: %w", serr)
	}

	return cred.Uid, nil
}

// Gateway serves one connection of the sendmail program: it names the
// caller by uid and passes the request to the panel. It never trusts a
// user name from the caller.
func Gateway(ctx context.Context, c *net.UnixConn, lookup LookupUser, dial Dialer) error {
	ctx, cancel := context.WithTimeout(ctx, gatewayTimeout)
	defer cancel()

	_ = c.SetDeadline(time.Now().Add(gatewayTimeout))

	answer := func(a Answer) error { return WriteAnswer(c, a) }

	// The whole request first: a caller that is still writing would get a
	// broken pipe instead of the answer.
	req, msg, err := ReadRequest(c)
	if err != nil {
		return answer(Answer{Result: Refused, Text: "malformed request"})
	}

	uid, err := PeerUID(c)
	if err != nil {
		_ = answer(Answer{Result: TempFail, Text: "cannot tell who is sending"})

		return err
	}

	if uid == 0 {
		return answer(Answer{Result: Refused, Text: "root does not send through Hostashi"})
	}

	name, err := lookup(uid)
	if err != nil {
		return answer(Answer{Result: Refused, Text: "this user is not a site user"})
	}

	req.User = name

	p, err := dial(ctx)
	if err != nil {
		_ = answer(Answer{Result: TempFail, Text: "the panel is not reachable, try again later"})

		return err
	}
	defer func() { _ = p.Close() }()

	if dl, ok := ctx.Deadline(); ok {
		_ = p.SetDeadline(dl)
	}

	if err := WriteRequest(p, req, msg); err != nil {
		_ = answer(Answer{Result: TempFail, Text: "the panel did not take the message"})

		return err
	}

	if cw, ok := p.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}

	ans, err := ReadAnswer(p)
	if err != nil {
		_ = answer(Answer{Result: TempFail, Text: "no answer from the panel"})

		return err
	}

	return answer(ans)
}

// GatewayMain runs the gateway for the connection systemd passes as file
// descriptor 3 (hostashi-mail.socket, Accept=yes).
func GatewayMain(ctx context.Context) error {
	if os.Getenv("LISTEN_FDS") != "1" || os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) {
		return errors.New("sitemail: the gateway runs from hostashi-mail.socket only")
	}

	f := os.NewFile(3, "connection")
	defer func() { _ = f.Close() }()

	fc, err := net.FileConn(f)
	if err != nil {
		return fmt.Errorf("sitemail: %w", err)
	}
	defer func() { _ = fc.Close() }()

	c, ok := fc.(*net.UnixConn)
	if !ok {
		return errors.New("sitemail: the connection is not a Unix socket")
	}

	return Gateway(ctx, c, SystemUser, DialIntake)
}
