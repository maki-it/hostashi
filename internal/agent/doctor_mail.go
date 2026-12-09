// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/maki-it/hostashi/internal/doctor"
	"github.com/maki-it/hostashi/internal/netaddrs"
)

// PostfixDeferred is Postfix's queue of messages that wait for another
// delivery attempt.
const PostfixDeferred = "/var/spool/postfix/deferred"

// ptrFor is how long a reverse lookup is reused: CheckMK runs the doctor
// every minute.
const ptrFor = time.Hour

// mailDoctor checks Postfix while sites send email (ADR-0097).
type mailDoctor struct {
	mu      sync.Mutex
	ptrs    []doctor.PTR
	checked time.Time
}

func (d *doctorOps) mailChecks(ctx context.Context) []doctor.Check {
	if d.mail == nil {
		return nil
	}

	st, err := d.mail.Status(ctx)

	c, ok := doctor.Mail(st, err)
	if !ok {
		return nil
	}

	out := []doctor.Check{c}
	if err != nil || st.State == "failed" {
		return out
	}

	n, qerr := countFiles(orDefault(d.env.PostfixDeferred, PostfixDeferred))

	return append(out, doctor.MailQueue(n, qerr), doctor.MailPTR(d.mailDoc.reverse(ctx, d.now())))
}

// countFiles counts the regular files below dir; a missing dir is empty.
func countFiles(dir string) (int, error) {
	n := 0

	err := filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if e.Type().IsRegular() {
			n++
		}

		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}

	return n, err
}

// reverse looks up the public addresses' PTR names and confirms them
// forward, at most once per ptrFor.
func (m *mailDoctor) reverse(ctx context.Context, now time.Time) []doctor.PTR {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.checked.IsZero() && now.Sub(m.checked) < ptrFor {
		return m.ptrs
	}

	addrs, err := netaddrs.Public()
	if err != nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	out := make([]doctor.PTR, 0, len(addrs))

	for _, a := range addrs {
		p := doctor.PTR{Addr: a}

		names, err := net.DefaultResolver.LookupAddr(ctx, a.String())
		if err != nil {
			p.Err = err
			out = append(out, p)

			continue
		}

		for _, n := range names {
			n = strings.TrimSuffix(n, ".")
			p.Names = append(p.Names, n)

			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", n)
			if err != nil {
				continue
			}

			for _, ip := range ips {
				if ip.Unmap() == a.Unmap() {
					p.Confirmed = append(p.Confirmed, n)

					break
				}
			}
		}

		out = append(out, p)
	}

	m.ptrs, m.checked = out, now

	return out
}
