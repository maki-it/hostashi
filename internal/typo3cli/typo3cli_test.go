// SPDX-License-Identifier: AGPL-3.0-or-later

package typo3cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestRun(t *testing.T) {
	const dir = "/home/shop/htdocs"

	for _, tc := range []struct{ kind, mode, script, command string }{
		{agentapi.TYPO3CacheFlush, agentapi.TYPO3Composer, dir + "/vendor/bin/typo3", "cache:flush"},
		{agentapi.TYPO3BackendLock, agentapi.TYPO3Classic, dir + "/typo3/sysext/core/bin/typo3", "backend:lock"},
		{agentapi.TYPO3BackendUnlock, agentapi.TYPO3Composer, dir + "/vendor/bin/typo3", "backend:unlock"},
	} {
		var out bytes.Buffer

		calls := 0

		err := run(t.Context(), []string{tc.kind, "8.4", tc.mode, dir}, 1001, &out, func(_ context.Context, wd, bin string, args []string, w io.Writer) error {
			calls++

			if wd != dir || bin != "/usr/bin/php8.4" || !slices.Equal(args, []string{tc.script, tc.command, "--no-interaction", "--no-ansi"}) {
				t.Errorf("%s: %s %s %v", tc.kind, wd, bin, args)
			}

			_, _ = io.WriteString(w, "done\n")

			return nil
		})
		if err != nil || calls != 1 || out.String() != "typo3 "+tc.command+"\ndone\n" {
			t.Errorf("%s: %v, %d calls, %q", tc.kind, err, calls, out.String())
		}
	}
}

// Every task the agent offers has a command, and nothing else has.
func TestCommandsMatchKinds(t *testing.T) {
	if len(commands) != len(agentapi.TYPO3TaskKinds) {
		t.Errorf("%d commands for %d kinds", len(commands), len(agentapi.TYPO3TaskKinds))
	}

	for _, k := range agentapi.TYPO3TaskKinds {
		if commands[k] == "" {
			t.Errorf("%s has no command", k)
		}
	}
}

func TestRunRefuses(t *testing.T) {
	never := func(context.Context, string, string, []string, io.Writer) error {
		t.Error("started")

		return nil
	}
	ok := []string{agentapi.TYPO3CacheFlush, "8.4", agentapi.TYPO3Composer, "/home/shop/htdocs"}

	if err := run(t.Context(), ok, 0, io.Discard, never); !errors.Is(err, ErrRoot) {
		t.Errorf("root: %v", err)
	}

	for i, bad := range []string{"cache:flush", "8.4/../../../bin/sh", "both", "htdocs"} {
		args := slices.Clone(ok)
		args[i] = bad

		if err := run(t.Context(), args, 1001, io.Discard, never); err == nil {
			t.Errorf("%v accepted", args)
		}
	}

	for _, args := range [][]string{nil, ok[:3], append(slices.Clone(ok), "--flag"), {ok[0], ok[1], ok[2], "/home/shop/../blog"}} {
		if err := run(t.Context(), args, 1001, io.Discard, never); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
}

func TestRunFailureAndOutputLimit(t *testing.T) {
	var out bytes.Buffer

	err := run(t.Context(), []string{agentapi.TYPO3CacheFlush, "8.4", agentapi.TYPO3Composer, "/home/shop/htdocs"}, 1001, &out,
		func(_ context.Context, _, _ string, _ []string, w io.Writer) error {
			for range 100 {
				if n, err := io.WriteString(w, strings.Repeat("x", 10_000)); n != 10_000 || err != nil {
					t.Fatalf("write: %d %v", n, err)
				}
			}

			return errors.New("exit status 1")
		})
	if err == nil || !strings.Contains(err.Error(), "cache:flush: exit status 1") {
		t.Errorf("err = %v", err)
	}

	if out.Len() > MaxOutput+100 || !strings.HasSuffix(out.String(), "[more output dropped]\n") {
		t.Errorf("%d bytes in the log", out.Len())
	}
}
