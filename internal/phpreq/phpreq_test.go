// SPDX-License-Identifier: AGPL-3.0-or-later

package phpreq

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var now = time.Unix(1_800_000_000, 0).UTC()

func line(ago time.Duration, mem uint64, path string) string {
	return fmt.Sprintf("%d GET 200 1500 %d 12.50 %s\n", now.Add(-ago).Unix(), mem, path)
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Join(dir, "blog"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "blog", name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestParse(t *testing.T) {
	req, ok := parse([]byte("1796743864 POST 500 3039995 44044288 0.99 /wp-admin/admin ajax.php"))
	if !ok {
		t.Fatal("did not parse")
	}

	if req.At.Unix() != 1796743864 || req.Method != "POST" || req.Status != 500 || req.DurationMicros != 3039995 ||
		req.MemoryBytes != 44044288 || req.CPUPercent != 0.99 || req.Path != "/wp-admin/admin ajax.php" {
		t.Errorf("got %+v", req)
	}

	// No nginx parameter: FPM writes "-".
	if req, ok := parse([]byte("1796743864 GET 200 1 2 0.00 -")); !ok || req.Path != "" {
		t.Errorf("dash path: %+v %v", req, ok)
	}

	long := strings.Repeat("a", 2*MaxPath)
	if req, ok := parse([]byte("1796743864 GET 200 1 2 0.00 /" + long)); !ok || len(req.Path) != MaxPath {
		t.Errorf("long path kept %d bytes", len(req.Path))
	}

	for _, bad := range []string{
		"", "garbage", "1796743864 GET 200 1 2 0.00",
		"x GET 200 1 2 0.00 /", "-5 GET 200 1 2 0.00 /", "1796743864 get 200 1 2 0.00 /",
		"1796743864 <script> 200 1 2 0.00 /", "1796743864 GET 2000 1 2 0.00 /", "1796743864 GET 200 -1 2 0.00 /",
		"1796743864 GET 200 1 -2 0.00 /", "1796743864 GET 200 1 2 NaN /", "1796743864 GET 200 1 2 -1 /",
		"1796743864 GETGETGETGETGETGET 200 1 2 0.00 /", "1796743864  GET 200 1 2 0.00 /",
	} {
		if _, ok := parse([]byte(bad)); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestReadTopAndWindow(t *testing.T) {
	dir := t.TempDir()

	var b strings.Builder

	b.WriteString(line(2*time.Hour, 900<<20, "/old")) // outside 1 h, inside 24 h

	for i := range 120 {
		b.WriteString(line(30*time.Minute, uint64(i+1)<<20, fmt.Sprintf("/p%d", i+1)))
	}

	b.WriteString("this line was written by the site\n")
	b.WriteString(line(time.Minute, 300<<20, "/export"))
	write(t, dir, File, b.String())

	r := Reader{Dir: dir}

	res, err := r.Read("blog", time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}

	if res.Count != 121 || res.Skipped != 1 || res.Truncated || res.WindowSeconds != 3600 {
		t.Errorf("count %d skipped %d truncated %v window %d", res.Count, res.Skipped, res.Truncated, res.WindowSeconds)
	}

	if len(res.Top) != Top || res.Top[0].Path != "/export" || res.Top[1].Path != "/p120" || res.Top[Top-1].Path != "/p72" {
		t.Errorf("top: %d, first %q, second %q, last %q", len(res.Top), res.Top[0].Path, res.Top[1].Path, res.Top[len(res.Top)-1].Path)
	}

	if res.MaxBytes != 300<<20 || res.MedianBytes != 61<<20 {
		t.Errorf("max %d median %d", res.MaxBytes>>20, res.MedianBytes>>20)
	}

	res, err = r.Read("blog", 24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}

	if res.Count != 122 || res.Top[0].Path != "/old" {
		t.Errorf("24 h: count %d, first %q", res.Count, res.Top[0].Path)
	}
}

func TestReadRotated(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, File+".1", line(20*time.Hour, 50<<20, "/yesterday")+line(10*time.Hour, 60<<20, "/night"))
	write(t, dir, File, line(5*time.Hour, 10<<20, "/today"))

	res, err := Reader{Dir: dir}.Read("blog", 24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}

	if res.Count != 3 || res.Top[0].Path != "/night" || res.Top[2].Path != "/today" {
		t.Errorf("got %+v", res)
	}

	// The current file reaches back before the window: the rotated one is
	// not read.
	write(t, dir, File, line(26*time.Hour, 1, "/older")+line(5*time.Hour, 10<<20, "/today"))

	res, err = Reader{Dir: dir}.Read("blog", 24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}

	if res.Count != 1 {
		t.Errorf("count %d, want 1", res.Count)
	}

	// Only a rotated file (no request since the rotation).
	if err := os.Remove(filepath.Join(dir, "blog", File)); err != nil {
		t.Fatal(err)
	}

	res, err = Reader{Dir: dir}.Read("blog", 24*time.Hour, now)
	if err != nil || res.Count != 2 {
		t.Errorf("rotated only: count %d err %v", res.Count, err)
	}
}

func TestReadMissing(t *testing.T) {
	res, err := Reader{Dir: t.TempDir()}.Read("blog", time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}

	if res.Count != 0 || res.Top == nil || len(res.Top) != 0 {
		t.Errorf("got %+v", res)
	}
}

func TestReadBudget(t *testing.T) {
	dir := t.TempDir()

	var b strings.Builder
	for i := range 1000 {
		b.WriteString(line(time.Duration(1000-i)*time.Second, uint64(i), "/x"))
	}

	write(t, dir, File, b.String())
	write(t, dir, File+".1", line(2*time.Hour, 1<<30, "/rotated"))

	l := len(line(time.Second, 999, "/x"))

	res, err := Reader{Dir: dir, MaxRead: int64(100*l + l/2)}.Read("blog", time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}

	// 100 whole lines after the cut fragment; the rotated file is not read.
	if !res.Truncated || res.Count != 100 || res.Skipped != 0 || res.MaxBytes != 999 || res.Top[Top-1].MemoryBytes != 950 {
		t.Errorf("truncated %v count %d skipped %d max %d", res.Truncated, res.Count, res.Skipped, res.MaxBytes)
	}
}

func TestReadLongLine(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, File, line(time.Minute, 1, "/a")+strings.Repeat("x", 3*MaxLine)+"\n"+line(time.Minute, 2, "/b"))

	res, err := Reader{Dir: dir}.Read("blog", time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}

	if res.Count != 2 || res.Skipped != 1 {
		t.Errorf("count %d skipped %d", res.Count, res.Skipped)
	}
}

func TestReadNotRegular(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "blog", File), 0o750); err != nil {
		t.Fatal(err)
	}

	if _, err := (Reader{Dir: dir}).Read("blog", time.Hour, now); err == nil {
		t.Error("a directory as log was read")
	}
}

func BenchmarkRead(b *testing.B) {
	dir := b.TempDir()

	if err := os.MkdirAll(filepath.Join(dir, "blog"), 0o750); err != nil {
		b.Fatal(err)
	}

	var sb strings.Builder
	for i := range 500_000 {
		sb.WriteString(line(time.Duration(500_000-i)*100*time.Millisecond, uint64(i*7919%(256<<20)), "/wp-admin/admin-ajax.php"))
	}

	if err := os.WriteFile(filepath.Join(dir, "blog", File), []byte(sb.String()), 0o600); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()

	for b.Loop() {
		if _, err := (Reader{Dir: dir}).Read("blog", 24*time.Hour, now); err != nil {
			b.Fatal(err)
		}
	}
}
