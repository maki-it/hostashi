// SPDX-License-Identifier: AGPL-3.0-or-later

package sitemail

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"strings"
	"sync"
	"time"

	"github.com/maki-it/hostashi/internal/secrets"
	"github.com/maki-it/hostashi/internal/store"
)

// PostfixAddr is where Postfix takes the panel's mail (ADR-0097 point 1):
// loopback, and only the user hostashi may connect (nftables).
const PostfixAddr = "127.0.0.1:10025"

// Store is what the panel's mail intake reads and writes.
type Store interface {
	SiteByName(ctx context.Context, name string) (store.Site, error)
	SiteMail(ctx context.Context, siteID int64) (store.SiteMail, bool, error)
	SiteDKIMKeys(ctx context.Context, siteID int64) (map[string]store.DKIMKey, error)
	AddDKIMKey(ctx context.Context, k store.DKIMKey) (bool, error)
	AddMailLog(ctx context.Context, e store.MailLogEntry) error
	SenderDomains(ctx context.Context, siteID int64) ([]store.SenderDomain, error)
	MailSentSince(ctx context.Context, siteID int64, t time.Time) (int, error)
	PruneMailLog(ctx context.Context, now time.Time) (int64, error)
}

// Sealer seals the DKIM keys with the server key (secrets.Box).
type Sealer interface {
	Seal(plaintext []byte, context string) ([]byte, error)
	Open(data []byte, context string) ([]byte, error)
}

// Deliver hands a signed message to Postfix.
type Deliver func(ctx context.Context, envelope string, rcpts []string, data []byte) error

// Panel takes the sites' mail from the gateway (ADR-0097): it checks the
// switch and the limits, sets the sender, signs and hands the message to
// Postfix, and logs it.
type Panel struct {
	Store Store
	Box   Sealer
	// Ready reports whether Postfix is installed and the firewall keeps
	// other users off its port; nil: ready.
	Ready   func(ctx context.Context) error
	Deliver Deliver
	Now     func() time.Time
	// OnLimit, if set, hears that a site reached a sending limit (kind
	// LimitHour, LimitDay or LimitServer); it runs in its own goroutine.
	OnLimit func(ctx context.Context, site, kind string, limit int)
	Log     *slog.Logger

	// mu makes the limit check and the log entry one step.
	mu     sync.Mutex
	pruned time.Time
}

func (p *Panel) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}

	return time.Now()
}

// Handle implements Handler.
func (p *Panel) Handle(ctx context.Context, user string, args []string, msg []byte) Answer {
	site, err := p.Store.SiteByName(ctx, user)
	if errors.Is(err, store.ErrNotFound) {
		return Answer{Result: Refused, Text: "this user is not a site"}
	}

	if err != nil {
		p.Log.ErrorContext(ctx, "mail: site", "user", user, "err", err)

		return Answer{Result: TempFail, Text: "the panel cannot read the site, try again later"}
	}

	m, ok, err := p.Store.SiteMail(ctx, site.ID)
	if err != nil {
		p.Log.ErrorContext(ctx, "mail: settings", "site", site.Name, "err", err)

		return Answer{Result: TempFail, Text: "the panel cannot read the site, try again later"}
	}

	if !ok || !m.Enabled {
		return TurnedOff(ctx, user, args, msg)
	}

	entry := store.MailLogEntry{SiteID: site.ID, At: p.now(), Size: len(msg)}

	refuse := func(res Result, kind, text string) Answer {
		entry.Result, entry.Reason = kind, text
		if err := p.Store.AddMailLog(ctx, entry); err != nil {
			p.Log.ErrorContext(ctx, "mail: log", "site", site.Name, "err", err)
		}

		return Answer{Result: res, Text: text}
	}

	if m.Paused {
		return refuse(Refused, store.SiteMailRefused, "an admin paused email for this site")
	}

	if p.Ready != nil {
		if err := p.Ready(ctx); err != nil {
			return refuse(TempFail, store.SiteMailFailed, "email is not ready on this server: "+err.Error())
		}
	}

	a, err := ParseArgs(args)
	if err != nil {
		return refuse(Refused, store.SiteMailRefused, err.Error())
	}

	domains, err := p.SenderDomains(ctx, site)
	if err != nil {
		p.Log.ErrorContext(ctx, "mail: sender domains", "site", site.Name, "err", err)

		return refuse(TempFail, store.SiteMailFailed, "the panel cannot read the site, try again later")
	}

	pr, err := Prepare(msg, a, domains, m.Sender, entry.At)
	if err != nil {
		return refuse(Refused, store.SiteMailRefused, err.Error())
	}

	entry.Sender, entry.Recipients, entry.Count, entry.MessageID = pr.Envelope, strings.Join(pr.Recipients, ","), len(pr.Recipients), pr.MessageID

	keys, err := p.keys(ctx, site.ID, pr.Domain)
	if err != nil {
		p.Log.ErrorContext(ctx, "mail: DKIM key", "site", site.Name, "domain", pr.Domain, "err", err)

		return refuse(TempFail, store.SiteMailFailed, "no DKIM key, try again later")
	}

	data, err := Sign(pr.Data, pr.Domain, keys)
	if err != nil {
		return refuse(Refused, store.SiteMailRefused, "cannot sign the message: "+err.Error())
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if text, kind, limit := p.overLimit(ctx, m, len(pr.Recipients), entry.At); text != "" {
		if kind != "" && p.OnLimit != nil {
			go p.OnLimit(context.WithoutCancel(ctx), site.Name, kind, limit)
		}

		return refuse(TempFail, store.SiteMailLimited, text)
	}

	if err := p.Deliver(ctx, pr.Envelope, pr.Recipients, data); err != nil {
		p.Log.ErrorContext(ctx, "mail: handoff to Postfix", "site", site.Name, "err", err)

		return refuse(TempFail, store.SiteMailFailed, "the mail server did not take the message, try again later")
	}

	entry.Result = store.SiteMailSent
	if err := p.Store.AddMailLog(ctx, entry); err != nil {
		p.Log.ErrorContext(ctx, "mail: log", "site", site.Name, "err", err)
	}

	p.prune(ctx, entry.At)

	return Answer{Result: Accepted, Text: "queued"}
}

// SenderDomains are the domains a site sends from: its own and the further
// ones whose DKIM record was found.
func (p *Panel) SenderDomains(ctx context.Context, site store.Site) ([]string, error) {
	extra, err := p.Store.SenderDomains(ctx, site.ID)
	if err != nil {
		return nil, err
	}

	out := site.AllDomains()

	for _, d := range extra {
		if !d.VerifiedAt.IsZero() {
			out = append(out, d.Domain)
		}
	}

	return out, nil
}

// prune drops log entries past MailLogKeep, at most once an hour; called
// with p.mu held.
func (p *Panel) prune(ctx context.Context, now time.Time) {
	if now.Sub(p.pruned) < time.Hour {
		return
	}

	p.pruned = now

	if _, err := p.Store.PruneMailLog(ctx, now); err != nil {
		p.Log.ErrorContext(ctx, "mail: prune log", "err", err)
	}
}

// The limits a site can reach, for Panel.OnLimit.
const (
	LimitHour   = "hour"
	LimitDay    = "day"
	LimitServer = "server"
)

// overLimit returns why n more recipients are too many, "" if they fit,
// and which limit it is (LimitHour, LimitDay or LimitServer) with its
// size; kind is empty when the limits could not be read.
func (p *Panel) overLimit(ctx context.Context, m store.SiteMail, n int, now time.Time) (text, kind string, limit int) {
	for _, l := range []struct {
		site  int64
		since time.Duration
		max   int
		kind  string
		what  string
	}{
		{m.SiteID, time.Hour, m.PerHour, LimitHour, "this site's limit of %d recipients per hour"},
		{m.SiteID, 24 * time.Hour, m.PerDay, LimitDay, "this site's limit of %d recipients in 24 hours"},
		{0, time.Hour, store.ServerMailPerHour, LimitServer, "the server's limit of %d recipients per hour"},
	} {
		sent, err := p.Store.MailSentSince(ctx, l.site, now.Add(-l.since))
		if err != nil {
			p.Log.ErrorContext(ctx, "mail: limits", "err", err)

			return "the panel cannot check the limits, try again later", "", 0
		}

		if sent+n > l.max {
			return "reached " + fmt.Sprintf(l.what, l.max), l.kind, l.max
		}
	}

	return "", "", 0
}

// keys returns the domain's DKIM keys and creates them on first use.
func (p *Panel) keys(ctx context.Context, siteID int64, domain string) (KeyPair, error) {
	for range 2 {
		all, err := p.Store.SiteDKIMKeys(ctx, siteID)
		if err != nil {
			return KeyPair{}, err
		}

		if k, ok := all[domain]; ok {
			return p.open(k)
		}

		kp, err := NewKeyPair()
		if err != nil {
			return KeyPair{}, err
		}

		r, err := p.Box.Seal(kp.RSA, secrets.DKIMContext(siteID, domain, secrets.DKIMRSA))
		if err != nil {
			return KeyPair{}, err
		}

		created, err := p.Store.AddDKIMKey(ctx, store.DKIMKey{SiteID: siteID, Domain: domain, RSA: r, CreatedAt: p.now()})
		if err != nil {
			return KeyPair{}, err
		}

		if created {
			return kp, nil
		}
	}

	return KeyPair{}, errors.New("sitemail: the DKIM key changed while it was created")
}

// open unseals a stored key pair.
func (p *Panel) open(k store.DKIMKey) (KeyPair, error) {
	r, err := p.Box.Open(k.RSA, secrets.DKIMContext(k.SiteID, k.Domain, secrets.DKIMRSA))
	if err != nil {
		return KeyPair{}, err
	}

	return KeyPair{RSA: r}, nil
}

// SiteKeys returns a site domain's DKIM keys, created on first use; for the
// records the site's mail card shows.
func (p *Panel) SiteKeys(ctx context.Context, siteID int64, domain string) (KeyPair, error) {
	return p.keys(ctx, siteID, domain)
}

// SMTPDeliver hands messages to Postfix at addr over SMTP on loopback;
// helo is the server's host name.
func SMTPDeliver(addr, helo string) Deliver {
	return func(ctx context.Context, envelope string, rcpts []string, data []byte) error {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()

		var d net.Dialer

		conn, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return err
		}

		if dl, ok := ctx.Deadline(); ok {
			_ = conn.SetDeadline(dl)
		}

		c, err := smtp.NewClient(conn, "localhost")
		if err != nil {
			_ = conn.Close()

			return err
		}
		defer func() { _ = c.Close() }()

		if err := c.Hello(helo); err != nil {
			return err
		}

		if err := c.Mail(envelope); err != nil {
			return err
		}

		for _, r := range rcpts {
			if err := c.Rcpt(r); err != nil {
				return err
			}
		}

		w, err := c.Data()
		if err != nil {
			return err
		}

		if _, err := w.Write(data); err != nil {
			return err
		}

		if err := w.Close(); err != nil {
			return err
		}

		return c.Quit()
	}
}
