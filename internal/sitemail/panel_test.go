// SPDX-License-Identifier: AGPL-3.0-or-later

package sitemail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-msgauth/dkim"

	"github.com/maki-it/hostashi/internal/mail/smtptest"
	"github.com/maki-it/hostashi/internal/secrets"
	"github.com/maki-it/hostashi/internal/store"
)

func TestPrepare(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	domains := []string{"shop.example", "www.shop.example"}

	cases := []struct {
		name, msg string
		args      Args
		env       string
		rcpts     []string
		has, not  []string
		err       string
	}{
		{
			name: "own From stays, Bcc goes",
			msg:  "From: Shop <info@shop.example>\nTo: a@x.test\nBcc: b@x.test\nSubject: hi\n\nbody\n",
			args: Args{Headers: true}, env: "info@shop.example", rcpts: []string{"a@x.test", "b@x.test"},
			has: []string{"From: \"Shop\" <info@shop.example>\r\n", "Subject: hi\r\n", "\r\n\r\nbody\r\n", "Message-ID: <", "Date: "},
			not: []string{"Bcc", "Reply-To"},
		},
		{
			name: "foreign From is refused",
			msg:  "From: Bob <bob@gmail.test>\r\nTo: a@x.test\r\n\r\nx",
			args: Args{Headers: true}, err: "bob@gmail.test is not on a domain of this site",
		},
		{
			name: "a script's Reply-To stays",
			msg:  "From: info@shop.example\nReply-To: bob@gmail.test\nTo: a@x.test\n\nx",
			args: Args{Headers: true}, env: "info@shop.example", rcpts: []string{"a@x.test"},
			has: []string{"Reply-To: bob@gmail.test\r\n"},
		},
		{
			name: "no From: the sender; recipients from the command line only without -t",
			msg:  "To: ignored@x.test\nSubject: s\n\nx", args: Args{Recipients: []string{"c@x.test"}},
			env: "wordpress@shop.example", rcpts: []string{"c@x.test"}, has: []string{"From: <wordpress@shop.example>\r\n"},
		},
		{
			name: "folded To, duplicates once",
			msg:  "From: info@www.shop.example\nTo: a@x.test,\n b@x.test\nCc: A@x.test\n\nx", args: Args{Headers: true},
			env: "info@www.shop.example", rcpts: []string{"a@x.test", "b@x.test"},
		},
		{name: "no recipients", msg: "Subject: s\n\nx", args: Args{Headers: true}, err: "no recipients"},
		{name: "malformed header", msg: " folded first\nTo: a@x.test\n\nx", args: Args{Headers: true}, err: "malformed"},
		{name: "two From", msg: "From: a@shop.example\nFrom: b@shop.example\nTo: a@x.test\n\nx", args: Args{Headers: true}, err: "more than one From"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := Prepare([]byte(c.msg), c.args, domains, "wordpress@shop.example", now)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err %v, want %q", err, c.err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if p.Envelope != c.env || strings.Join(p.Recipients, " ") != strings.Join(c.rcpts, " ") {
				t.Fatalf("envelope %q recipients %v", p.Envelope, p.Recipients)
			}

			for _, h := range c.has {
				if !strings.Contains(string(p.Data), h) {
					t.Errorf("missing %q in\n%s", h, p.Data)
				}
			}

			for _, h := range c.not {
				if strings.Contains(string(p.Data), h) {
					t.Errorf("unexpected %q in\n%s", h, p.Data)
				}
			}
		})
	}

	if _, err := Prepare([]byte("To: a@x.test\n\nx"), Args{Headers: true}, domains, "x@other.test", now); err == nil {
		t.Fatal("a sender outside the site's domains was taken")
	}

	var many strings.Builder

	many.WriteString("To: ")

	for i := range MaxRecipients + 1 {
		fmt.Fprintf(&many, "r%c%s@x.test,", rune('a'+i%26), strings.Repeat("x", i/26))
	}

	if _, err := Prepare([]byte(strings.TrimSuffix(many.String(), ",")+"\n\nx"), Args{Headers: true}, domains, "wordpress@shop.example", now); err == nil {
		t.Fatal("more than MaxRecipients taken")
	}
}

func TestParseArgs(t *testing.T) {
	a, err := ParseArgs([]string{"-t", "-i", "-fme@x", "-F", "Me", "a@x.test", "--", "-b@x.test"})
	if err != nil || !a.Headers || strings.Join(a.Recipients, " ") != "a@x.test -b@x.test" {
		t.Fatalf("%+v %v", a, err)
	}

	if _, err := ParseArgs([]string{"-bs"}); err == nil {
		t.Fatal("-bs accepted")
	}
}

func TestSignVerifies(t *testing.T) {
	kp, err := NewKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	recs, err := DKIMRecords("shop.example", kp)
	if err != nil {
		t.Fatal(err)
	}

	txt := map[string]string{}
	for _, r := range recs {
		txt[r.Name] = r.Value
	}

	p, err := Prepare([]byte("From: info@shop.example\nTo: a@x.test\nSubject: s\n\nline\n"), Args{Headers: true},
		[]string{"shop.example"}, "wordpress@shop.example", time.Now())
	if err != nil {
		t.Fatal(err)
	}

	signed, err := Sign(p.Data, p.Domain, kp)
	if err != nil {
		t.Fatal(err)
	}

	vs, err := dkim.VerifyWithOptions(bytes.NewReader(signed), &dkim.VerifyOptions{LookupTXT: func(name string) ([]string, error) {
		if v, ok := txt[name]; ok {
			return []string{v}, nil
		}

		return nil, errors.New("no record " + name)
	}})
	if err != nil {
		t.Fatal(err)
	}

	if len(vs) != 1 {
		t.Fatalf("%d signatures", len(vs))
	}

	for _, v := range vs {
		if v.Err != nil || v.Domain != "shop.example" {
			t.Fatalf("signature %+v: %v", v, v.Err)
		}
	}
}

type panelEnv struct {
	st   *store.Store
	srv  *smtptest.Server
	p    *Panel
	site store.Site
	now  time.Time
}

func newPanel(t *testing.T) *panelEnv {
	t.Helper()

	ctx := context.Background()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = st.Close() })

	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	site, err := st.CreateSite(ctx, "shop", "default", "8.4", []string{"shop.example"}, now)
	if err != nil {
		t.Fatal(err)
	}

	box, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}

	srv := smtptest.New(t, smtptest.NoTLS)
	e := &panelEnv{st: st, srv: srv, site: site, now: now}
	e.p = &Panel{
		Store: st, Box: box, Deliver: SMTPDeliver(srv.Addr, "host.test"),
		Now: func() time.Time { return e.now }, Log: slog.New(slog.DiscardHandler),
	}

	return e
}

func TestPanel(t *testing.T) {
	ctx := context.Background()
	e := newPanel(t)
	msg := []byte("Reply-To: Someone <x@gmail.test>\nTo: a@x.test, b@x.test\nSubject: s\n\nhello\n")

	if a := e.p.Handle(ctx, "shop", []string{"-t", "-i"}, msg); a.Result != Refused || !strings.Contains(a.Text, "turned off") {
		t.Fatalf("mail off: %+v", a)
	}

	if a := e.p.Handle(ctx, "nobody", []string{"-t"}, msg); a.Result != Refused {
		t.Fatalf("unknown user: %+v", a)
	}

	type hit struct {
		site, kind string
		limit      int
	}

	hits := make(chan hit, 1)
	e.p.OnLimit = func(_ context.Context, site, kind string, limit int) { hits <- hit{site, kind, limit} }

	m := store.DefaultSiteMail(e.site.ID, "shop.example")
	m.Enabled, m.PerHour, m.PerDay = true, 3, 500

	if err := e.st.SetSiteMail(ctx, m, e.now); err != nil {
		t.Fatal(err)
	}

	if a := e.p.Handle(ctx, "shop", []string{"-t", "-i"}, msg); a.Result != Accepted {
		t.Fatalf("send: %+v", a)
	}

	got := e.srv.Messages()
	if len(got) != 1 || got[0].From != "wordpress@shop.example" || strings.Join(got[0].To, " ") != "a@x.test b@x.test" {
		t.Fatalf("Postfix got %+v", got)
	}

	if !strings.Contains(got[0].Data, "DKIM-Signature:") || !strings.Contains(got[0].Data, "Reply-To: Someone <x@gmail.test>") {
		t.Fatalf("message:\n%s", got[0].Data)
	}

	// Two more recipients pass the hourly limit of 3.
	if a := e.p.Handle(ctx, "shop", []string{"-t"}, msg); a.Result != TempFail || !strings.Contains(a.Text, "per hour") {
		t.Fatalf("over the limit: %+v", a)
	}

	// Admins hear of it.
	select {
	case h := <-hits:
		if h != (hit{"shop", LimitHour, 3}) {
			t.Fatalf("limit reported as %+v", h)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("limit not reported")
	}

	// An hour later the limit is free again.
	e.now = e.now.Add(time.Hour + time.Second)
	if a := e.p.Handle(ctx, "shop", []string{"-t"}, msg); a.Result != Accepted {
		t.Fatalf("after an hour: %+v", a)
	}

	// The key is the same for every message of the domain.
	keys, err := e.st.SiteDKIMKeys(ctx, e.site.ID)
	if err != nil || len(keys) != 1 {
		t.Fatalf("keys %v %v", keys, err)
	}

	m.Paused = true
	if err := e.st.SetSiteMail(ctx, m, e.now); err != nil {
		t.Fatal(err)
	}

	if a := e.p.Handle(ctx, "shop", []string{"-t"}, msg); a.Result != Refused || !strings.Contains(a.Text, "paused") {
		t.Fatalf("paused: %+v", a)
	}

	log, err := e.st.SiteMailLog(ctx, e.site.ID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}

	var results []string
	for _, l := range log {
		results = append(results, l.Result)
	}

	if strings.Join(results, " ") != "refused sent limited sent" {
		t.Fatalf("log %v", results)
	}

	if log[1].Recipients != "a@x.test,b@x.test" || log[1].Count != 2 || log[1].Sender != "wordpress@shop.example" {
		t.Fatalf("log entry %+v", log[1])
	}

	// Not ready (no Postfix) and a mail server that refuses: try later.
	m.Paused = false
	_ = e.st.SetSiteMail(ctx, m, e.now)
	e.p.Ready = func(context.Context) error { return errors.New("Postfix is not installed") }

	if a := e.p.Handle(ctx, "shop", []string{"-t"}, []byte("To: z@x.test\n\nx")); a.Result != TempFail {
		t.Fatalf("not ready: %+v", a)
	}

	e.p.Ready = nil
	e.p.Deliver = func(context.Context, string, []string, []byte) error { return errors.New("down") }

	if a := e.p.Handle(ctx, "shop", []string{"-t"}, []byte("To: z@x.test\n\nx")); a.Result != TempFail {
		t.Fatalf("Postfix down: %+v", a)
	}
}

func TestPanelSenderDomains(t *testing.T) {
	ctx := context.Background()
	e := newPanel(t)

	m := store.DefaultSiteMail(e.site.ID, "shop.example")
	m.Enabled = true

	if err := e.st.SetSiteMail(ctx, m, e.now); err != nil {
		t.Fatal(err)
	}

	msg := []byte("From: Info <info@news.example>\nTo: a@x.test\nSubject: s\n\nhello\n")

	// A foreign domain is refused, also once it is added but not verified.
	if a := e.p.Handle(ctx, "shop", []string{"-t"}, msg); a.Result != Refused || !strings.Contains(a.Text, "sender domain") {
		t.Fatalf("foreign: %+v", a)
	}

	if err := e.st.AddSenderDomain(ctx, e.site.ID, "news.example", e.now); err != nil {
		t.Fatal(err)
	}

	if a := e.p.Handle(ctx, "shop", []string{"-t"}, msg); a.Result != Refused {
		t.Fatalf("not verified: %+v", a)
	}

	if err := e.st.VerifySenderDomain(ctx, e.site.ID, "news.example", e.now); err != nil {
		t.Fatal(err)
	}

	if a := e.p.Handle(ctx, "shop", []string{"-t"}, msg); a.Result != Accepted {
		t.Fatalf("verified: %+v", a)
	}

	got := e.srv.Messages()
	if len(got) != 1 || got[0].From != "info@news.example" || !strings.Contains(got[0].Data, "d=news.example;") {
		t.Fatalf("Postfix got %+v", got)
	}
}
