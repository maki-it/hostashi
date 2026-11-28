// SPDX-License-Identifier: AGPL-3.0-or-later

// Package crlines turns terminal output that redraws a line with carriage
// returns, such as Git's "Counting objects: 1% (2/183)\r..." progress, into
// plain lines that keep only the last state of each line. A CRLF line end
// counts as a plain line end.
package crlines

import (
	"bytes"
	"io"
	"strings"
)

// MaxLine is how long a line may grow without a line end before the Writer
// passes it on as it is, so a stream without any line end stays bounded.
const MaxLine = 64 << 10

// Writer passes whole lines on to W, each reduced to the text after its last
// carriage return. Flush passes on the unfinished last line. It is not safe
// for concurrent use.
type Writer struct {
	W io.Writer

	cur []byte
	// cr: a carriage return was the last byte; the next byte decides
	// whether it ends the line (CRLF) or starts it over.
	cr bool
}

// Write takes p and passes on every line it completes.
func (w *Writer) Write(p []byte) (int, error) {
	for _, c := range p {
		switch c {
		case '\n':
			w.cr = false
			w.cur = append(w.cur, '\n')

			if err := w.emit(); err != nil {
				return 0, err
			}
		case '\r':
			w.cr = true
		default:
			if w.cr {
				w.cur = w.cur[:0]
				w.cr = false
			}

			w.cur = append(w.cur, c)

			if len(w.cur) >= MaxLine {
				if err := w.emit(); err != nil {
					return 0, err
				}
			}
		}
	}

	return len(p), nil
}

// Flush passes on the unfinished last line, if any.
func (w *Writer) Flush() error {
	w.cr = false

	return w.emit()
}

func (w *Writer) emit() error {
	if len(w.cur) == 0 {
		return nil
	}

	_, err := w.W.Write(w.cur)
	w.cur = w.cur[:0]

	return err
}

// String is s with every line reduced to the text after its last carriage
// return. Text without a carriage return comes back unchanged.
func String(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}

	var b bytes.Buffer

	b.Grow(len(s))

	w := Writer{W: &b}
	_, _ = w.Write([]byte(s))
	_ = w.Flush()

	return b.String()
}
