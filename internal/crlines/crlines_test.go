// SPDX-License-Identifier: AGPL-3.0-or-later

package crlines

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestString(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"empty", "", ""},
		{"no carriage return", "a\nb\n", "a\nb\n"},
		{
			"git progress", "Enumerating objects: 3, done.\nCounting objects:  33% (1/3)\rCounting objects:  66% (2/3)\rCounting objects: 100% (3/3)\rCounting objects: 100% (3/3), done.\nTotal 3\n",
			"Enumerating objects: 3, done.\nCounting objects: 100% (3/3), done.\nTotal 3\n",
		},
		{"crlf", "a\r\nb\r\n", "a\nb\n"},
		{"several carriage returns before the line end", "a\r\r\nb\n", "a\nb\n"},
		{"redraw then crlf", "1%\r2%\r\n", "2%\n"},
		{"unfinished last line", "x\n10%\r20%", "x\n20%"},
		{"carriage return at the end", "x\n10%\r", "x\n10%"},
		{"carriage return at the start", "\rabc\n", "abc\n"},
		{"shorter redraw keeps only the new text", "long text\rok\n", "ok\n"},
		{"empty redraw keeps the old text", "keep\r\r\n", "keep\n"},
		{"blank lines stay", "a\n\n\nb", "a\n\n\nb"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := String(tc.in); got != tc.want {
				t.Errorf("String(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// Split anywhere, the stream gives the same lines as one write.
func TestWriterChunks(t *testing.T) {
	in := "Counting objects:  50% (1/2)\rCounting objects: 100% (2/2)\rCounting objects: 100% (2/2), done.\r\nTotal 2\n10%\r20%"
	want := String(in)

	for size := 1; size <= len(in); size++ {
		var b bytes.Buffer

		w := Writer{W: &b}

		for i := 0; i < len(in); i += size {
			end := min(i+size, len(in))

			n, err := w.Write([]byte(in[i:end]))
			if err != nil || n != end-i {
				t.Fatalf("size %d: Write = %d, %v", size, n, err)
			}
		}

		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}

		if b.String() != want {
			t.Fatalf("size %d: %q, want %q", size, b.String(), want)
		}
	}
}

// Only whole lines go out before Flush.
func TestWriterHoldsLine(t *testing.T) {
	var b bytes.Buffer

	w := Writer{W: &b}
	_, _ = w.Write([]byte("done\n50%\r"))

	if b.String() != "done\n" {
		t.Fatalf("before flush: %q", b.String())
	}

	_ = w.Flush()
	_ = w.Flush()

	if b.String() != "done\n50%" {
		t.Fatalf("after flush: %q", b.String())
	}
}

func TestWriterLongLine(t *testing.T) {
	var b bytes.Buffer

	w := Writer{W: &b}
	long := strings.Repeat("x", MaxLine+10)
	_, _ = w.Write([]byte(long))

	if b.Len() != MaxLine {
		t.Fatalf("passed on %d bytes, want %d", b.Len(), MaxLine)
	}

	_ = w.Flush()

	if b.String() != long {
		t.Fatal("long line changed")
	}
}

type failWriter struct{}

var errWrite = errors.New("write failed")

func (failWriter) Write([]byte) (int, error) { return 0, errWrite }

func TestWriterError(t *testing.T) {
	w := Writer{W: failWriter{}}

	if _, err := w.Write([]byte("a\n")); !errors.Is(err, errWrite) {
		t.Fatalf("Write: %v", err)
	}

	_, _ = w.Write([]byte("b"))

	if err := w.Flush(); !errors.Is(err, errWrite) {
		t.Fatalf("Flush: %v", err)
	}
}
