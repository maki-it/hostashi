// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/sitemail"
	"github.com/maki-it/hostashi/internal/store"
)

// Email from sites (ADR-0097). The site's switch, sender and limits live
// in the panel database; Postfix is installed through the agent when the
// first site turns mail on.

// ErrNoSiteMail: this panel runs without the agent's mail operations.
var ErrNoSiteMail = errors.New("hosting: email from sites is not available on this server")

// MailAgent is the part of the agent site mail uses.
type MailAgent interface {
	MailEngineStatus(ctx context.Context) (agentapi.MailEngineStatus, error)
	MailEngineSet(ctx context.Context, req agentapi.MailEngineSetRequest) (agentapi.MailEngineStatus, error)
	// ServerAddrs are the server's public addresses, for SPF.
	ServerAddrs(ctx context.Context) ([]netip.Addr, error)
}

// ServerAddrs calls net.addrs.
func (a RPCAgent) ServerAddrs(ctx context.Context) ([]netip.Addr, error) {
	r, err := agentapi.ServerAddrs.Call(ctx, a.C, agentapi.ServerAddrsRequest{})
	if err != nil {
		return nil, err
	}

	out := make([]netip.Addr, 0, len(r.Addrs))

	for _, s := range r.Addrs {
		if a, err := netip.ParseAddr(s); err == nil {
			out = append(out, a)
		}
	}

	return out, nil
}

// MailEngineStatus calls mail.engine.status.
func (a RPCAgent) MailEngineStatus(ctx context.Context) (agentapi.MailEngineStatus, error) {
	return agentapi.MailEngineStatusOp.Call(ctx, a.C, agentapi.MailEngineStatusRequest{})
}

// MailEngineSet calls mail.engine.set.
func (a RPCAgent) MailEngineSet(ctx context.Context, req agentapi.MailEngineSetRequest) (agentapi.MailEngineStatus, error) {
	return agentapi.MailEngineSet.Call(ctx, a.C, req)
}

// siteMail is the state of the feature on this panel.
type siteMail struct {
	agent MailAgent
	panel *sitemail.Panel
	// lookup reads TXT records for the DNS check (sitemail.SystemTXT).
	lookup sitemail.LookupTXT

	mu      sync.Mutex
	ready   error
	checked time.Time
}

// readyFor is how long a readiness answer is reused.
const readyFor = 30 * time.Second

// EnableSiteMail sets the agent and the intake for email from sites and
// returns the intake's handler. Without it the mail routes answer
// ErrNoSiteMail and the intake refuses every message.
func (s *Service) EnableSiteMail(a MailAgent, p *sitemail.Panel) sitemail.Handler {
	s.mail = &siteMail{agent: a, panel: p, lookup: sitemail.SystemTXT}
	p.Ready = s.mailReady

	return p.Handle
}

// mailReady reports whether Postfix runs and the firewall keeps local
// users off its port; the intake asks it for every message.
func (s *Service) mailReady(ctx context.Context) error {
	m := s.mail

	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.checked.IsZero() && s.now().Sub(m.checked) < readyFor {
		return m.ready
	}

	st, err := m.agent.MailEngineStatus(ctx)

	switch {
	case err != nil:
		m.ready = fmt.Errorf("the agent did not answer: %w", err)
	case !st.Firewall:
		m.ready = errors.New("the firewall of Hostashi is off")
	case st.State != agentapi.ScanEngineOn:
		m.ready = fmt.Errorf("the mail server is %s", st.State)
	case !st.Running:
		m.ready = errors.New("the mail server is not running")
	default:
		m.ready = nil
	}

	m.checked = s.now()

	return m.ready
}

// SiteMailView is a site's email: the switch, what it sent, the records
// to publish and the state of Postfix.
type SiteMailView struct {
	Settings store.SiteMail
	// Domains are the site's domains, the choices of the sender's domain.
	Domains []string
	// SentHour and SentDay count the recipients sent.
	SentHour, SentDay int
	// Records are the DKIM records of the sender's domain; none before
	// mail was turned on once.
	Records []sitemail.Record
	Engine  agentapi.MailEngineStatus
}

// SiteMail returns a site's email.
func (s *Service) SiteMail(ctx context.Context, name string) (SiteMailView, error) {
	if s.mail == nil {
		return SiteMailView{}, ErrNoSiteMail
	}

	site, err := s.Get(ctx, name)
	if err != nil {
		return SiteMailView{}, err
	}

	return s.siteMailView(ctx, site)
}

func (s *Service) siteMailView(ctx context.Context, site store.Site) (SiteMailView, error) {
	m, ok, err := s.st.SiteMail(ctx, site.ID)
	if err != nil {
		return SiteMailView{}, err
	}

	if !ok {
		m = store.DefaultSiteMail(site.ID, firstOr(site.Domains))
	}

	v := SiteMailView{Settings: m, Domains: site.AllDomains()}
	now := s.now()

	if v.SentHour, err = s.st.MailSentSince(ctx, site.ID, now.Add(-time.Hour)); err != nil {
		return SiteMailView{}, err
	}

	if v.SentDay, err = s.st.MailSentSince(ctx, site.ID, now.Add(-24*time.Hour)); err != nil {
		return SiteMailView{}, err
	}

	keys, err := s.st.SiteDKIMKeys(ctx, site.ID)
	if err != nil {
		return SiteMailView{}, err
	}

	if domain := domainOfAddr(m.Sender); domain != "" {
		if k, ok := keys[domain]; ok {
			kp, err := s.mail.panel.SiteKeys(ctx, k.SiteID, domain)
			if err != nil {
				return SiteMailView{}, err
			}

			if v.Records, err = sitemail.DKIMRecords(domain, kp); err != nil {
				return SiteMailView{}, err
			}
		}
	}

	// The page shows Postfix's state; an agent that does not answer
	// leaves it empty rather than failing the page.
	if st, err := s.mail.agent.MailEngineStatus(ctx); err == nil {
		v.Engine = st
	} else {
		s.log.WarnContext(ctx, "mail engine status", "err", err)
	}

	return v, nil
}

func firstOr(list []string) string {
	if len(list) == 0 {
		return ""
	}

	return list[0]
}

func domainOfAddr(addr string) string {
	at := strings.LastIndexByte(addr, '@')
	if at < 0 {
		return ""
	}

	return strings.ToLower(addr[at+1:])
}

// localPartRe is a plain local part: what a script's sender needs, no
// quoting.
var localPartRe = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9._+-]{0,62}[a-z0-9])?$`)

// SiteMailChange changes a site's email; nil fields stay. Paused and the
// limits are for admins only (ADR-0097 point 6); the caller checks.
type SiteMailChange struct {
	Enabled *bool
	Sender  *string
	Paused  *bool
	PerHour *int
	PerDay  *int
}

// SetSiteMail changes a site's email. Turning it on the first time on the
// server starts the Postfix install; it also creates the sender domain's
// DKIM keys, so the records can be published before the first message.
func (s *Service) SetSiteMail(ctx context.Context, actor int64, name string, ch SiteMailChange) (SiteMailView, error) {
	if s.mail == nil {
		return SiteMailView{}, ErrNoSiteMail
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	site, err := s.Get(ctx, name)
	if err != nil {
		return SiteMailView{}, err
	}

	if site.State != store.SiteActive {
		return SiteMailView{}, ErrState
	}

	if !site.Account {
		return SiteMailView{}, fmt.Errorf("%w: the site has no account that could send email", ErrInvalid)
	}

	old, ok, err := s.st.SiteMail(ctx, site.ID)
	if err != nil {
		return SiteMailView{}, err
	}

	if !ok {
		old = store.DefaultSiteMail(site.ID, firstOr(site.Domains))
	}

	m := old
	m.UpdatedBy = actor

	if ch.Enabled != nil {
		m.Enabled = *ch.Enabled
	}

	if ch.Paused != nil {
		m.Paused = *ch.Paused
	}

	if ch.Sender != nil {
		m.Sender = strings.ToLower(strings.TrimSpace(*ch.Sender))
	}

	if ch.PerHour != nil {
		m.PerHour = *ch.PerHour
	}

	if ch.PerDay != nil {
		m.PerDay = *ch.PerDay
	}

	if err := checkSiteMail(m, site); err != nil {
		return SiteMailView{}, err
	}

	if m.Enabled && !old.Enabled {
		st, err := s.mail.agent.MailEngineStatus(ctx)
		if err != nil {
			return SiteMailView{}, err
		}

		if !st.Firewall {
			return SiteMailView{}, fmt.Errorf("%w: Hostashi's firewall is off (--no-firewall), so nothing keeps other users off the mail server; email from sites stays off", ErrInvalid)
		}

		if st.State != agentapi.ScanEngineOn {
			if _, err := s.mail.agent.MailEngineSet(ctx, agentapi.MailEngineSetRequest{On: true}); err != nil {
				return SiteMailView{}, err
			}
		}

		if _, err := s.mail.panel.SiteKeys(ctx, site.ID, domainOfAddr(m.Sender)); err != nil {
			return SiteMailView{}, err
		}
	}

	if err := s.st.SetSiteMail(ctx, m, s.now()); err != nil {
		return SiteMailView{}, err
	}

	type fields struct {
		Enabled bool   `json:"enabled"`
		Paused  bool   `json:"paused"`
		Sender  string `json:"sender"`
		PerHour int    `json:"perHour"`
		PerDay  int    `json:"perDay"`
	}

	s.auditChange(ctx, actor, "site.mail.set", name, nil,
		store.FieldsOf(fields{old.Enabled, old.Paused, old.Sender, old.PerHour, old.PerDay}),
		store.FieldsOf(fields{m.Enabled, m.Paused, m.Sender, m.PerHour, m.PerDay}))

	// Readiness may have changed with Postfix's install.
	s.mail.mu.Lock()
	s.mail.checked = time.Time{}
	s.mail.mu.Unlock()

	return s.siteMailView(ctx, site)
}

func checkSiteMail(m store.SiteMail, site store.Site) error {
	local, domain, ok := strings.Cut(m.Sender, "@")
	if !ok || !localPartRe.MatchString(local) {
		return fmt.Errorf("%w: the sender must be a plain address such as wordpress@%s", ErrInvalid, firstOr(site.Domains))
	}

	if !slices.Contains(site.AllDomains(), domain) {
		return fmt.Errorf("%w: the sender's domain must be one of the site's domains", ErrInvalid)
	}

	if m.PerHour < 1 || m.PerHour > 10000 || m.PerDay < 1 || m.PerDay > 100000 {
		return fmt.Errorf("%w: limits from 1 to 10000 recipients per hour and 1 to 100000 per day", ErrInvalid)
	}

	if m.PerHour > m.PerDay {
		return fmt.Errorf("%w: the hourly limit is larger than the daily one", ErrInvalid)
	}

	return nil
}

// SiteMailLog returns a site's sent and refused messages, newest first.
func (s *Service) SiteMailLog(ctx context.Context, name string, before int64, limit int) ([]store.MailLogEntry, error) {
	if s.mail == nil {
		return nil, ErrNoSiteMail
	}

	site, err := s.Get(ctx, name)
	if err != nil {
		return nil, err
	}

	return s.st.SiteMailLog(ctx, site.ID, before, limit)
}

// dnsTimeout bounds the DNS check of one domain.
const dnsTimeout = 10 * time.Second

// SiteMailDNS checks the DKIM, SPF and DMARC records of the site's sender
// domain (ADR-0097 point 8). It only reports; nothing depends on it. A
// site that never turned mail on has no DKIM keys yet, so only SPF and
// DMARC are checked.
func (s *Service) SiteMailDNS(ctx context.Context, name string) (string, []sitemail.DNSCheck, error) {
	v, err := s.SiteMail(ctx, name)
	if err != nil {
		return "", nil, err
	}

	domain := domainOfAddr(v.Settings.Sender)
	if domain == "" {
		return "", []sitemail.DNSCheck{}, nil
	}

	addrs, err := s.mail.agent.ServerAddrs(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "server addresses for SPF", "err", err)
	}

	ctx, cancel := context.WithTimeout(ctx, dnsTimeout)
	defer cancel()

	return domain, sitemail.CheckDNS(ctx, s.mail.lookup, domain, v.Records, addrs), nil
}
