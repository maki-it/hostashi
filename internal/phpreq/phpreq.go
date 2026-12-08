// SPDX-License-Identifier: AGPL-3.0-or-later

// Package phpreq reads the request log of a site's PHP-FPM pool and finds
// the requests that needed the most memory (ADR-0096).
//
// The pool writes one line per finished request (internal/php):
//
//	<unix seconds> <method> <status> <duration µs> <peak bytes> <cpu %> <path>
//
// The site's own PHP code can write to that file, so every line is
// untrusted: lines that do not parse are counted and skipped, and every
// field is bounded.
package phpreq

import (
	"bufio"
	"bytes"
	"cmp"
	"container/heap"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// File is the name of the request log in the site's PHP log directory.
const File = "requests.log"

// Limits of one read.
const (
	// MaxRead is how many bytes of log one read looks at, over the current
	// and the last rotated file together: about 500,000 requests.
	MaxRead = 64 << 20
	// MaxLine is the longest line taken; longer ones are skipped.
	MaxLine = 4096
	// MaxPath is how much of a path is kept; the rest is cut.
	MaxPath = 512
	// Top is how many requests the answer lists.
	Top = 50
)

// Reader reads the request logs under Dir/<site>/.
type Reader struct {
	Dir string
	// MaxRead overrides the package's MaxRead, for tests; 0 for MaxRead.
	MaxRead int64
}

// Read returns the requests of site within window before now. A site
// without a log (no PHP, or no request since the pool got the log) is an
// empty answer, not an error.
func (r Reader) Read(site string, window time.Duration, now time.Time) (agentapi.PHPRequestsResponse, error) {
	budget := r.MaxRead
	if budget <= 0 {
		budget = MaxRead
	}

	since := now.Add(-window)
	agg := newAggregate()
	dir := filepath.Join(r.Dir, site)

	// The current file first, then the last rotated one (logrotate's
	// delaycompress leaves it uncompressed) if the window reaches back
	// before the current file's first line.
	for _, name := range []string{File, File + ".1"} {
		if budget <= 0 {
			agg.truncated = true

			break
		}

		first, used, err := readTail(filepath.Join(dir, name), budget, since, agg)
		if errors.Is(err, fs.ErrNotExist) {
			if name == File {
				continue
			}

			break
		}

		if err != nil {
			return agentapi.PHPRequestsResponse{}, err
		}

		budget -= used

		if first.IsZero() || !first.After(since) {
			break
		}
	}

	return agg.response(now, window), nil
}

// readTail reads at most budget bytes from the end of path and adds the
// lines at or after since to agg. It returns the time of the first line it
// parsed (zero for none) and how many bytes it read.
func readTail(path string, budget int64, since time.Time, agg *aggregate) (time.Time, int64, error) {
	f, err := os.Open(path) //nolint:gosec // path is Dir, a checked site name and a constant
	if err != nil {
		return time.Time{}, 0, err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return time.Time{}, 0, fmt.Errorf("phpreq: %w", err)
	}

	if !st.Mode().IsRegular() {
		return time.Time{}, 0, fmt.Errorf("phpreq: %s is not a regular file", path)
	}

	size := st.Size()
	start := max(size-budget, 0)

	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return time.Time{}, 0, fmt.Errorf("phpreq: %w", err)
	}

	br := bufio.NewReaderSize(io.LimitReader(f, size-start), 64<<10)

	// Starting in the middle of the file: the first line is a fragment.
	if start > 0 {
		agg.truncated = true

		if err := skipLine(br); err != nil {
			return time.Time{}, size - start, nil //nolint:nilerr // EOF: nothing after the fragment
		}
	}

	var first time.Time

	for {
		line, err := readLine(br)
		if line != nil {
			at, ok := agg.add(line, since)
			if ok && first.IsZero() {
				first = at
			}
		}

		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return first, size - start, fmt.Errorf("phpreq: %w", err)
		}
	}

	return first, size - start, nil
}

// readLine returns the next line without its newline. A line longer than
// MaxLine is consumed and returned as an empty, unparsable slice.
func readLine(br *bufio.Reader) ([]byte, error) {
	var buf []byte

	long := false

	for {
		chunk, err := br.ReadSlice('\n')
		if !long {
			if len(buf)+len(chunk) > MaxLine+1 {
				long, buf = true, buf[:0]
			} else {
				buf = append(buf, chunk...)
			}
		}

		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}

		if long {
			return []byte{}, err
		}

		if len(buf) == 0 && err != nil {
			return nil, err
		}

		return bytes.TrimSuffix(buf, []byte("\n")), err
	}
}

func skipLine(br *bufio.Reader) error {
	for {
		_, err := br.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}

		return err
	}
}

// raw is a parsed line whose method and path still point into the line,
// so that only the requests that make the list cost an allocation.
type raw struct {
	req          agentapi.PHPRequest
	method, path []byte
}

func (r raw) request() agentapi.PHPRequest {
	out := r.req
	out.Method = string(r.method)

	if p := r.path; len(p) > 0 && !(len(p) == 1 && p[0] == '-') {
		// "-": no nginx parameter, a request that did not come through a site.
		out.Path = string(p[:min(len(p), MaxPath)])
	}

	return out
}

// parse reads one line of the log.
func parse(line []byte) (agentapi.PHPRequest, bool) {
	r, ok := parseRaw(line)
	if !ok {
		return agentapi.PHPRequest{}, false
	}

	return r.request(), true
}

func parseRaw(line []byte) (raw, bool) {
	var f [6][]byte

	rest := line
	for i := range f {
		var ok bool

		f[i], rest, ok = bytes.Cut(rest, []byte(" "))
		if !ok || len(f[i]) == 0 {
			return raw{}, false
		}
	}

	sec, err := strconv.ParseInt(string(f[0]), 10, 64)
	if err != nil || sec <= 0 {
		return raw{}, false
	}

	method := f[1]
	if len(method) > 16 || !upper(method) {
		return raw{}, false
	}

	status, err := strconv.Atoi(string(f[2]))
	if err != nil || status < 100 || status > 999 {
		return raw{}, false
	}

	dur, err := strconv.ParseUint(string(f[3]), 10, 63)
	if err != nil {
		return raw{}, false
	}

	mem, err := strconv.ParseUint(string(f[4]), 10, 63)
	if err != nil {
		return raw{}, false
	}

	cpu, err := strconv.ParseFloat(string(f[5]), 64)
	if err != nil || !(cpu >= 0 && cpu <= 1e6) { // also NaN
		return raw{}, false
	}

	return raw{
		req:    agentapi.PHPRequest{At: time.Unix(sec, 0).UTC(), Status: status, DurationMicros: dur, MemoryBytes: mem, CPUPercent: cpu},
		method: method, path: rest,
	}, true
}

func upper(s []byte) bool {
	for i := range len(s) {
		if s[i] < 'A' || s[i] > 'Z' {
			return false
		}
	}

	return len(s) > 0
}

// aggregate collects the requests of one read.
type aggregate struct {
	mem       []uint64
	top       topHeap
	skipped   int
	truncated bool
}

func newAggregate() *aggregate { return &aggregate{} }

// add parses line and counts it if it is at or after since. It returns the
// request's time and whether the line parsed.
func (a *aggregate) add(line []byte, since time.Time) (time.Time, bool) {
	r, ok := parseRaw(line)
	if !ok {
		a.skipped++

		return time.Time{}, false
	}

	at := r.req.At
	if at.Before(since) {
		return at, true
	}

	a.mem = append(a.mem, r.req.MemoryBytes)

	if len(a.top) < Top {
		heap.Push(&a.top, r.request())
	} else if less(a.top[0], r.req) {
		a.top[0] = r.request()
		heap.Fix(&a.top, 0)
	}

	return at, true
}

func (a *aggregate) response(now time.Time, window time.Duration) agentapi.PHPRequestsResponse {
	out := agentapi.PHPRequestsResponse{
		At: now.UTC(), WindowSeconds: int64(window / time.Second), Count: len(a.mem),
		Skipped: a.skipped, Truncated: a.truncated, Top: []agentapi.PHPRequest(a.top),
	}

	if len(a.mem) > 0 {
		slices.Sort(a.mem)
		out.MedianBytes = a.mem[len(a.mem)/2]
		out.MaxBytes = a.mem[len(a.mem)-1]
	}

	// Highest memory first; the newest first among equals.
	slices.SortFunc(out.Top, func(x, y agentapi.PHPRequest) int {
		if c := cmp.Compare(y.MemoryBytes, x.MemoryBytes); c != 0 {
			return c
		}

		return y.At.Compare(x.At)
	})

	if out.Top == nil {
		out.Top = []agentapi.PHPRequest{}
	}

	return out
}

// less orders requests by memory, the older one first among equals, so
// the heap's root is the one to drop.
func less(x, y agentapi.PHPRequest) bool {
	if x.MemoryBytes != y.MemoryBytes {
		return x.MemoryBytes < y.MemoryBytes
	}

	return x.At.Before(y.At)
}

// topHeap is a min-heap of the heaviest requests seen so far.
type topHeap []agentapi.PHPRequest

func (h topHeap) Len() int           { return len(h) }
func (h topHeap) Less(i, j int) bool { return less(h[i], h[j]) }
func (h topHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }

func (h *topHeap) Push(x any) { *h = append(*h, x.(agentapi.PHPRequest)) } //nolint:forcetypeassert // heap API

func (h *topHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]

	return x
}
