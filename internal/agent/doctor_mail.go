// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/maki-it/hostashi/internal/doctor"
)

// PostfixDeferred is Postfix's queue of messages that wait for another
// delivery attempt.
const PostfixDeferred = "/var/spool/postfix/deferred"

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

	// The reverse DNS check runs in the panel: the agent has no network
	// (IPAddressDeny=any), so its lookups always failed.
	return append(out, doctor.MailQueue(n, qerr))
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
