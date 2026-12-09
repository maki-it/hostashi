// SPDX-License-Identifier: AGPL-3.0-or-later

package sitemail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestCheckSendmailArgs(t *testing.T) {
	ok := [][]string{
		nil,
		{"-t", "-i"},
		{"-t", "-i", "-fbounce@example.com"},
		{"-t", "-f", "bounce@example.com", "-F", "Shop"},
		{"-oi", "-r", "a@example.com", "b@example.org"},
		{"-i", "--", "a@example.com", "-b@example.com"},
	}
	for _, a := range ok {
		if err := CheckSendmailArgs(a); err != nil {
			t.Errorf("%q refused: %v", a, err)
		}
	}

	bad := [][]string{
		{"-bs"},
		{"-q"},
		{"-C", "/etc/evil.cf"},
		{"-t", "-f"},
		{"-O", "QueueDirectory=/tmp"},
		{""},
		{"--", ""},
		{"a@example.com\nBcc: x@example.com"},
		make([]string, maxArgs+1),
		{strings.Repeat("a", maxArg+1)},
	}
	for _, a := range bad {
		if err := CheckSendmailArgs(a); err == nil {
			t.Errorf("%.40q accepted", a)
		}
	}
}

func TestRequestRoundTrip(t *testing.T) {
	var b bytes.Buffer

	msg := []byte("To: a@example.com\r\n\r\nHallo\n")
	if err := WriteRequest(&b, Request{Args: []string{"-t", "-i"}, User: "shop"}, msg); err != nil {
		t.Fatal(err)
	}

	req, got, err := ReadRequest(&b)
	if err != nil {
		t.Fatal(err)
	}

	if req.User != "shop" || strings.Join(req.Args, " ") != "-t -i" || !bytes.Equal(got, msg) {
		t.Fatalf("got %+v %q", req, got)
	}
}

func TestReadRequestLimits(t *testing.T) {
	cases := map[string]string{
		"no header end":  strings.Repeat("x", maxHeader+10),
		"unknown field":  `{"args":[],"cmd":"rm"}` + "\n",
		"not json":       "hello\n",
		"bad arg":        `{"args":["a\nb"]}` + "\n",
		"too large body": `{"args":[]}` + "\n" + strings.Repeat("x", MaxMessage+1),
	}
	for name, in := range cases {
		if _, _, err := ReadRequest(strings.NewReader(in)); !errors.Is(err, ErrProtocol) {
			t.Errorf("%s: err %v", name, err)
		}
	}

	// A message of exactly MaxMessage bytes passes.
	in := `{"args":[]}` + "\n" + strings.Repeat("x", MaxMessage)
	if _, msg, err := ReadRequest(strings.NewReader(in)); err != nil || len(msg) != MaxMessage {
		t.Fatalf("max size: %d %v", len(msg), err)
	}
}

func TestAnswerRoundTrip(t *testing.T) {
	for _, a := range []Answer{{Accepted, "queued"}, {Refused, "off"}, {TempFail, "limit"}} {
		var b bytes.Buffer
		if err := WriteAnswer(&b, a); err != nil {
			t.Fatal(err)
		}

		got, err := ReadAnswer(&b)
		if err != nil || got != a {
			t.Fatalf("%+v -> %+v %v", a, got, err)
		}
	}

	var b bytes.Buffer

	_ = WriteAnswer(&b, Answer{Refused, "line\nbreak\x00"})

	if strings.Count(b.String(), "\n") != 1 {
		t.Fatalf("control characters kept: %q", b.String())
	}

	if _, err := ReadAnswer(strings.NewReader("2 nope\n")); err == nil {
		t.Fatal("unknown code accepted")
	}
}

// pipeDialer serves each connection with serve, in memory.
func pipeDialer(serve func(net.Conn)) Dialer {
	return func(context.Context) (net.Conn, error) {
		a, b := unixPair()

		go func() { defer func() { _ = b.Close() }(); serve(b) }()

		return a, nil
	}
}

// unixPair returns two connected Unix sockets (CloseWrite works on them).
func unixPair() (*net.UnixConn, *net.UnixConn) {
	dir, err := os.MkdirTemp("", "sitemail")
	if err != nil {
		panic(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "s"), Net: "unix"})
	if err != nil {
		panic(err)
	}
	defer func() { _ = ln.Close() }()

	var (
		srv *net.UnixConn
		wg  sync.WaitGroup
	)

	wg.Add(1)

	go func() { defer wg.Done(); srv, _ = ln.AcceptUnix() }()

	addr, _ := ln.Addr().(*net.UnixAddr)

	cli, err := net.DialUnix("unix", nil, addr)
	if err != nil {
		panic(err)
	}

	wg.Wait()

	return cli, srv
}

func TestSendmail(t *testing.T) {
	var gotArgs []string

	var gotMsg []byte

	answer := Answer{Accepted, ""}
	dial := pipeDialer(func(c net.Conn) {
		req, msg, err := ReadRequest(c)
		if err != nil {
			_ = WriteAnswer(c, Answer{Refused, err.Error()})

			return
		}

		gotArgs, gotMsg = req.Args, msg
		_ = WriteAnswer(c, answer)
	})

	var stderr bytes.Buffer

	code := Sendmail(context.Background(), []string{"-t", "-i"}, strings.NewReader("To: a@example.com\n\nhi\n"), &stderr, dial)
	if code != 0 || strings.Join(gotArgs, " ") != "-t -i" || string(gotMsg) != "To: a@example.com\n\nhi\n" {
		t.Fatalf("code %d args %q msg %q stderr %q", code, gotArgs, gotMsg, stderr.String())
	}

	answer = Answer{Refused, "sending email is turned off for this site"}

	stderr.Reset()

	if code := Sendmail(context.Background(), []string{"-t"}, strings.NewReader("x"), &stderr, dial); code != 1 || !strings.Contains(stderr.String(), "turned off") {
		t.Fatalf("refused: code %d stderr %q", code, stderr.String())
	}

	answer = Answer{TempFail, "limit reached"}

	if code := Sendmail(context.Background(), nil, strings.NewReader("x"), io.Discard, dial); code != 75 {
		t.Fatalf("tempfail: code %d", code)
	}

	stderr.Reset()

	if code := Sendmail(context.Background(), []string{"-bs"}, strings.NewReader("x"), &stderr, dial); code != exUsage || !strings.Contains(stderr.String(), "-bs") {
		t.Fatalf("usage: code %d stderr %q", code, stderr.String())
	}

	if code := Sendmail(context.Background(), nil, strings.NewReader(strings.Repeat("x", MaxMessage+1)), io.Discard, dial); code != 1 {
		t.Fatalf("too large: code %d", code)
	}

	down := func(context.Context) (net.Conn, error) { return nil, fmt.Errorf("sitemail: %w", os.ErrNotExist) }

	stderr.Reset()

	if code := Sendmail(context.Background(), nil, strings.NewReader("x"), &stderr, down); code != 75 || !strings.Contains(stderr.String(), "not available") {
		t.Fatalf("down: code %d stderr %q", code, stderr.String())
	}
}

func TestGatewayNamesTheCaller(t *testing.T) {
	myUID := uint32(os.Getuid())

	var seen Request

	panel := pipeDialer(func(c net.Conn) {
		req, _, err := ReadRequest(c)
		if err != nil {
			return
		}

		seen = req
		_ = WriteAnswer(c, Answer{Accepted, ""})
	})

	run := func(lookup LookupUser, req Request) Answer {
		t.Helper()

		cli, srv := unixPair()
		defer func() { _ = cli.Close() }()

		done := make(chan struct{})

		go func() {
			defer close(done)
			defer func() { _ = srv.Close() }()

			_ = Gateway(context.Background(), srv, lookup, panel)
		}()

		if err := WriteRequest(cli, req, []byte("To: a@example.com\n\nx\n")); err != nil {
			t.Fatal(err)
		}

		_ = cli.CloseWrite()

		ans, err := ReadAnswer(cli)
		if err != nil {
			t.Fatal(err)
		}

		<-done

		return ans
	}

	lookup := func(uid uint32) (string, error) {
		if uid != myUID {
			return "", errors.New("wrong uid")
		}

		return "shop", nil
	}

	// The caller cannot pick the user: the gateway overwrites it.
	ans := run(lookup, Request{Args: []string{"-t"}, User: "othersite"})
	if myUID == 0 {
		if ans.Result != Refused || !strings.Contains(ans.Text, "root") {
			t.Fatalf("root: %+v", ans)
		}

		return
	}

	if ans.Result != Accepted || seen.User != "shop" {
		t.Fatalf("answer %+v, panel saw user %q", ans, seen.User)
	}

	unknown := func(uint32) (string, error) { return "", errors.New("no such user") }
	if ans := run(unknown, Request{Args: []string{}}); ans.Result != Refused {
		t.Fatalf("unknown uid: %+v", ans)
	}
}

func TestIntake(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "in.sock")

	ln, err := ListenIntake(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}

	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode: %v %v", fi.Mode(), err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	var got string

	go func() {
		done <- ServeIntake(ctx, ln, func(_ context.Context, user string, _ []string, msg []byte) Answer {
			got = user + ":" + string(msg)

			return TurnedOff(ctx, user, nil, msg)
		}, slog.New(slog.DiscardHandler))
	}()

	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}

	_ = WriteRequest(c, Request{Args: []string{}, User: "shop"}, []byte("m"))
	_ = c.CloseWrite()

	ans, err := ReadAnswer(c)
	if err != nil || ans.Result != Refused || got != "shop:m" {
		t.Fatalf("answer %+v %v, handler saw %q", ans, err, got)
	}

	_ = c.Close()

	// Without a user the handler never runs.
	got = ""
	c, _ = net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	_ = WriteRequest(c, Request{Args: []string{}}, []byte("m"))
	_ = c.CloseWrite()

	if ans, _ := ReadAnswer(c); ans.Result != Refused || got != "" {
		t.Fatalf("no user: %+v, handler saw %q", ans, got)
	}

	_ = c.Close()

	// A second listener replaces a stale socket.
	cancel()

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	ln2, err := ListenIntake(context.Background(), path)
	if err != nil {
		t.Fatalf("stale socket: %v", err)
	}

	_ = ln2.Close()
}
