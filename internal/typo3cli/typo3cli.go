// SPDX-License-Identifier: AGPL-3.0-or-later

// Package typo3cli runs a fixed command of a site's own TYPO3 (ADR-0102).
//
// It is one of the packages that may start processes (os/exec), with this
// narrow scope: Main only works inside hostashi-typo3-task@<site>.service,
// as the site user (it refuses uid 0), and starts nothing but the site's
// PHP CLI binary (/usr/bin/php<version>, version checked against
// agentapi.PHPVersions) with TYPO3's command line tool below the project
// folder and one of the fixed commands. No argument comes from the panel;
// there is no shell. The tool belongs to the site, so its output is
// untrusted: only the first MaxOutput bytes reach the log.
package typo3cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
)

const (
	// PHPBin is the prefix of the PHP CLI binaries.
	PHPBin = "/usr/bin/php"
	// MaxOutput bounds what a command writes to the log.
	MaxOutput = 256 << 10
)

// ErrRoot: the runner never runs as root.
var ErrRoot = errors.New("typo3cli: must not run as root")

// commands are the TYPO3 commands by task kind.
var commands = map[string]string{
	agentapi.TYPO3CacheFlush:    "cache:flush",
	agentapi.TYPO3BackendLock:   "backend:lock",
	agentapi.TYPO3BackendUnlock: "backend:unlock",
}

// scripts are TYPO3's command line tools by mode, below the project folder.
var scripts = map[string]string{
	agentapi.TYPO3Composer: "vendor/bin/typo3",
	agentapi.TYPO3Classic:  "typo3/sysext/core/bin/typo3",
}

// Command returns the binary and the arguments of a task.
func Command(kind, php, mode, dir string) (bin string, args []string, err error) {
	cmd, ok := commands[kind]
	if !ok {
		return "", nil, fmt.Errorf("typo3cli: unknown task %q", kind)
	}

	if err := agentapi.ValidatePHPVersion(php); err != nil {
		return "", nil, fmt.Errorf("typo3cli: %w", err)
	}

	script, ok := scripts[mode]
	if !ok {
		return "", nil, fmt.Errorf("typo3cli: unknown mode %q", mode)
	}

	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || strings.ContainsAny(dir, "\n\x00") {
		return "", nil, fmt.Errorf("typo3cli: invalid path %q", dir)
	}

	return PHPBin + php, []string{filepath.Join(dir, script), cmd, "--no-interaction", "--no-ansi"}, nil
}

// start runs one command; tests replace it.
type start func(ctx context.Context, dir, bin string, args []string, out io.Writer) error

func startCmd(ctx context.Context, dir, bin string, args []string, out io.Writer) error {
	cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204 -- fixed binary and checked arguments, no shell
	cmd.Dir = dir
	cmd.Stdout = out
	cmd.Stderr = out

	return cmd.Run()
}

// Main is `hostashi typo3-run KIND PHP MODE DIR`.
func Main(ctx context.Context, args []string, euid int, out io.Writer) error {
	return run(ctx, args, euid, out, startCmd)
}

func run(ctx context.Context, args []string, euid int, out io.Writer, start start) error {
	if euid == 0 {
		return ErrRoot
	}

	if len(args) != 4 {
		return errors.New("typo3cli: usage: hostashi typo3-run KIND PHP MODE DIR")
	}

	bin, argv, err := Command(args[0], args[1], args[2], args[3])
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "typo3 %s\n", argv[1])

	if err := start(ctx, args[3], bin, argv, &limited{w: out, n: MaxOutput}); err != nil {
		return fmt.Errorf("typo3cli: %s: %w", argv[1], err)
	}

	return nil
}

// limited passes n bytes on and drops the rest, so a command that writes
// without end still finishes and does not fill the disk.
type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.n <= 0 {
		return len(p), nil
	}

	cut := p[:min(len(p), l.n)]
	l.n -= len(cut)

	if _, err := l.w.Write(cut); err != nil {
		return 0, err
	}

	if l.n == 0 {
		_, _ = io.WriteString(l.w, "\n[more output dropped]\n")
	}

	return len(p), nil
}
