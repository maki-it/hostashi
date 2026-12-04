// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/statuspage"
	"github.com/maki-it/hostashi/internal/store"
)

// ErrParkedNotFound means the domain is not parked.
var ErrParkedNotFound = errors.New("hosting: the domain is not parked")

// ParkedPageID is the page id of a parked domain.
func ParkedPageID(p store.Parked) string {
	if p.Page == 0 {
		return statuspage.BuiltinParking
	}

	return pageAgentID(p.Page)
}

// parkCovers reports whether a parked domain has a certificate valid for
// at least margin. Its domain never changes, so the name always fits.
func (s *Service) parkCovers(p store.Parked, margin time.Duration) bool {
	return !p.TLSNotAfter.IsZero() && s.now().Add(margin).Before(p.TLSNotAfter)
}

// ParkedTLSActive reports whether the domain is served over HTTPS now.
func (s *Service) ParkedTLSActive(p store.Parked) bool { return p.TLSLive }

// ParkedDomains returns the parked domains sorted by domain.
func (s *Service) ParkedDomains(ctx context.Context) ([]store.Parked, error) {
	return s.st.ParkedDomains(ctx)
}

// ParkedDomain returns one parked domain.
func (s *Service) ParkedDomain(ctx context.Context, domain string) (store.Parked, error) {
	p, err := s.st.ParkedDomain(ctx, strings.ToLower(domain))
	if errors.Is(err, store.ErrNotFound) {
		return store.Parked{}, ErrParkedNotFound
	}

	return p, err
}

// SetParked parks a domain or changes its page and HTTPS. page "" is the
// built-in parking page. With HTTPS the certificate comes in the
// background; until then the domain is served over HTTP. owner is the
// agency acting (ADR-0088 addendum 1), 0 for admins and managers: a new
// domain belongs to it, and a domain parked by anyone else is
// ErrParkedNotFound for it.
func (s *Service) SetParked(ctx context.Context, actor, owner int64, domain, page string, tls bool) (store.Parked, error) {
	domain = strings.ToLower(domain)
	if err := agentapi.ValidateDomain(domain); err != nil {
		return store.Parked{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	// An own certificate needs no ACME client.
	if tls && s.issuer == nil {
		if cur, err := s.st.ParkedDomain(ctx, domain); err != nil || cur.TLSSource != store.TLSCustom {
			return store.Parked{}, ErrNoTLS
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkReserved([]string{domain}); err != nil {
		return store.Parked{}, err
	}

	if err := s.checkParkedOwner(ctx, owner, domain, true); err != nil {
		return store.Parked{}, err
	}

	ref, page, err := s.parkingPage(ctx, page)
	if err != nil {
		return store.Parked{}, err
	}

	old, existed, err := s.st.PutParked(ctx, domain, owner, ref, tls, s.now())

	switch {
	case errors.Is(err, store.ErrDomainTaken):
		return store.Parked{}, fmt.Errorf("%w: %s", ErrDomainTaken, domain)
	case errors.Is(err, store.ErrNotFound):
		return store.Parked{}, ErrPageNotFound
	case err != nil:
		return store.Parked{}, err
	}

	if err := s.applyWeb(ctx); err != nil {
		if rerr := s.st.RestoreParked(context.WithoutCancel(ctx), domain, old, existed, s.now()); rerr != nil {
			s.log.ErrorContext(ctx, "restore parked domain after failed change", "domain", domain, "err", rerr)
		}

		return store.Parked{}, err
	}

	var was map[string]string
	if existed {
		was = map[string]string{"pageId": strconv.FormatInt(old.Page, 10), "tls": strconv.FormatBool(old.TLS)}
	}

	s.auditChange(ctx, actor, "parked.set", domain, map[string]string{"page": page, "tls": strconv.FormatBool(tls)},
		was, map[string]string{"pageId": strconv.FormatInt(ref, 10), "tls": strconv.FormatBool(tls)})

	if tls {
		s.Kick()
	}

	return s.st.ParkedDomain(ctx, domain)
}

// parkingPage resolves the page of a parked domain: "" is the default
// parking page, the built-in id is 0, anything else must be a stored
// parking page. It returns the store reference and the page id for the
// audit log.
func (s *Service) parkingPage(ctx context.Context, page string) (int64, string, error) {
	if page == "" {
		n, err := s.st.DefaultStatusPage(ctx, statuspage.KindParking)
		if err != nil || n == 0 {
			return 0, statuspage.BuiltinParking, err
		}

		return n, pageAgentID(n), nil
	}

	if page == statuspage.BuiltinParking {
		return 0, statuspage.BuiltinParking, nil
	}

	ref, ok := parsePageID(page)
	if !ok {
		return 0, "", ErrPageNotFound
	}

	p, err := s.st.StatusPageByID(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		return 0, "", ErrPageNotFound
	}

	if err != nil {
		return 0, "", err
	}

	if p.Kind != statuspage.KindParking {
		return 0, "", fmt.Errorf("%w: %q is a maintenance page, choose a parking page", ErrInvalid, p.Name)
	}

	return ref, page, nil
}

// checkParkedOwner checks that owner may act on the parked domain: 0 (an
// admin or manager) always, an agency only on its own. A domain that is
// not parked is fine if free is true (parking it is new) and
// ErrParkedNotFound otherwise. The caller holds s.mu.
func (s *Service) checkParkedOwner(ctx context.Context, owner int64, domain string, free bool) error {
	if owner == 0 {
		return nil
	}

	p, err := s.st.ParkedDomain(ctx, domain)

	switch {
	case errors.Is(err, store.ErrNotFound) && free:
		return nil
	case errors.Is(err, store.ErrNotFound):
		return ErrParkedNotFound
	case err != nil:
		return err
	case p.Owner != owner:
		return ErrParkedNotFound
	}

	return nil
}

// ParkedDomainsOf returns the parked domains an agency owns (ADR-0088
// addendum 1).
func (s *Service) ParkedDomainsOf(ctx context.Context, owner int64) ([]store.Parked, error) {
	return s.st.ParkedDomainsOf(ctx, owner)
}

// SetParkedOwner hands a parked domain to an agency, or back to the server
// with owner 0 (ADR-0088 addendum 1). The caller checks that the actor is
// an admin. The web server serves the domain as before; nothing is
// applied.
func (s *Service) SetParkedOwner(ctx context.Context, actor int64, domain string, owner int64) (store.Parked, error) {
	domain = strings.ToLower(domain)

	s.mu.Lock()
	defer s.mu.Unlock()

	old, err := s.st.SetParkedOwner(ctx, domain, owner, s.now())

	switch {
	case errors.Is(err, store.ErrNotFound):
		return store.Parked{}, ErrParkedNotFound
	case errors.Is(err, store.ErrNotAgency):
		return store.Parked{}, fmt.Errorf("%w: only an agency can own a parked domain", ErrInvalid)
	case err != nil:
		return store.Parked{}, err
	}

	s.auditChange(ctx, actor, "parked.owner", domain, nil,
		map[string]string{"owner": s.ownerName(ctx, old.Owner)}, map[string]string{"owner": s.ownerName(ctx, owner)})

	return s.st.ParkedDomain(ctx, domain)
}

// ownerName is the account name of a parked domain's owner for the audit
// log; "" is the server.
func (s *Service) ownerName(ctx context.Context, owner int64) string {
	if owner == 0 {
		return ""
	}

	u, err := s.st.UserByID(ctx, owner)
	if err != nil {
		return strconv.FormatInt(owner, 10)
	}

	return u.Username
}

// ParkedOwnerName is the account name of a parked domain's owner, "" for
// the server; for admins, who manage the owners.
func (s *Service) ParkedOwnerName(ctx context.Context, p store.Parked) string {
	if p.Owner == 0 {
		return ""
	}

	return s.ownerName(ctx, p.Owner)
}

// DeleteParked ends the parking of a domain. owner is as for SetParked.
func (s *Service) DeleteParked(ctx context.Context, actor, owner int64, domain string) error {
	domain = strings.ToLower(domain)

	s.mu.Lock()
	defer s.mu.Unlock()

	old, err := s.st.ParkedDomain(ctx, domain)
	if errors.Is(err, store.ErrNotFound) || err == nil && owner != 0 && old.Owner != owner {
		return ErrParkedNotFound
	}

	if err != nil {
		return err
	}

	if err := s.st.DeleteParked(ctx, domain); err != nil {
		return err
	}

	if err := s.applyWeb(ctx); err != nil {
		if rerr := s.st.ReinsertParked(context.WithoutCancel(ctx), []store.Parked{old}); rerr != nil {
			s.log.ErrorContext(ctx, "restore parked domain after failed delete", "domain", domain, "err", rerr)
		}

		return err
	}

	s.audit(ctx, actor, "parked.delete", domain, nil)

	return nil
}

// renewParked gets or renews the certificates of parked domains that want
// HTTPS, one after the other.
func (s *Service) renewParked(ctx context.Context) {
	parked, err := s.st.ParkedDomains(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "parked certificate check", "err", err)

		return
	}

	for _, p := range parked {
		if ctx.Err() != nil {
			return
		}

		if !s.parkRenewDue(p) {
			continue
		}

		if err := s.issueParked(ctx, p); err != nil {
			s.log.WarnContext(ctx, "certificate of a parked domain failed", "domain", p.Domain, "err", err)

			if rerr := s.st.SetParkedTLSError(context.WithoutCancel(ctx), p.ID, err.Error(), s.now()); rerr != nil {
				s.log.ErrorContext(ctx, "record certificate failure", "domain", p.Domain, "err", rerr)
			}
		}
	}
}

func (s *Service) issueParked(ctx context.Context, p store.Parked) error {
	ctx, cancel := context.WithTimeout(ctx, issueTimeout)
	defer cancel()

	info, err := s.obtain(ctx, agentapi.ParkName(p.ID), []string{p.Domain}, store.ChallengeHTTP)
	if err != nil {
		return err
	}

	if err := s.st.SetParkedCert(ctx, p.ID, info.NotAfter, s.now()); err != nil {
		return err
	}

	s.log.InfoContext(ctx, "certificate installed", "parked", p.Domain, "notAfter", info.NotAfter)

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.applyWeb(ctx); err != nil {
		return errors.Join(errors.New("certificate installed, but the web server change failed"), err)
	}

	return nil
}

// ParkRequest says which domains of a site to park when the site is
// deleted (ADR-0048), and how.
type ParkRequest struct {
	Domains []string // at least one, all of them the site's
	Page    string   // "" is the default parking page
	TLS     bool
	Confirm string // the site's name, typed again
	// Owner is the agency the parked domains belong to (ADR-0088
	// addendum 1); 0 for server-wide.
	Owner int64
}

// DeleteAndPark deletes an active site and parks the chosen domains of it
// (ADR-0048). The site's vhost and the parked domains swap in one web
// state, so the domains are answered all the time. If that web state fails,
// nothing changed. If removing the site stops halfway, the site stays in
// state deleting with its domains parked, and Delete finishes the job.
func (s *Service) DeleteAndPark(ctx context.Context, actor int64, name string, req ParkRequest) error {
	if req.Confirm != name {
		return fmt.Errorf("%w: type the site's name to confirm", ErrInvalid)
	}

	if len(req.Domains) == 0 {
		return fmt.Errorf("%w: choose at least one domain to park", ErrInvalid)
	}

	if req.TLS && s.issuer == nil {
		return ErrNoTLS
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	site, err := s.Get(ctx, name)
	if err != nil {
		return err
	}

	if site.State != store.SiteActive {
		return ErrState
	}

	domains, err := chosenDomains(site, req.Domains)
	if err != nil {
		return err
	}

	ref, page, err := s.parkingPage(ctx, req.Page)
	if err != nil {
		return err
	}

	err = s.st.ParkSiteDomains(ctx, name, req.Owner, domains, ref, req.TLS, s.now())

	switch {
	case errors.Is(err, store.ErrNotFound):
		return ErrPageNotFound
	case err != nil:
		return err
	}

	if req.TLS {
		s.keepSiteCert(ctx, site, domains)
	}

	if err := s.applyWeb(ctx); err != nil {
		if rerr := s.st.UnparkSiteDomains(context.WithoutCancel(ctx), name, domains, s.now()); rerr != nil {
			s.log.ErrorContext(ctx, "undo parking after failed delete", "site", name, "err", rerr)
		}

		return err
	}

	s.audit(ctx, actor, "site.park", name, map[string]string{
		"domains": strings.Join(domains, " "), "page": page, "tls": strconv.FormatBool(req.TLS),
	})

	if req.TLS {
		s.Kick()
	}

	if err := s.removeOfflineSite(ctx, actor, name); err != nil {
		return err
	}

	s.audit(ctx, actor, "site.delete", name, nil)

	return nil
}

// keepSiteCert copies the site's certificate to each parked domain it
// covers, so the first web state serves them over HTTPS (ADR-0048
// addendum 1). A domain it cannot copy for gets a new certificate in the
// background, as before; failures are only logged.
func (s *Service) keepSiteCert(ctx context.Context, site store.Site, domains []string) {
	if !s.now().Before(site.TLSNotAfter) {
		return
	}

	for _, d := range domains {
		if !agentapi.CertCovers(site.TLSDomains, d) {
			continue
		}

		p, err := s.st.ParkedDomain(ctx, d)
		if err != nil {
			s.log.WarnContext(ctx, "keep certificate for parked domain", "domain", d, "err", err)

			continue
		}

		info, err := s.ag.TLSCopy(ctx, agentapi.TLSCopyRequest{From: site.Name, To: agentapi.ParkName(p.ID), Domains: []string{d}})
		if err != nil {
			s.log.WarnContext(ctx, "keep certificate for parked domain", "domain", d, "err", err)

			continue
		}

		if site.TLSCertSource == store.TLSCustom {
			err = s.st.SetParkedCustomCert(ctx, p.ID, info.NotAfter, info.Trusted, s.now())
		} else {
			err = s.st.SetParkedCert(ctx, p.ID, info.NotAfter, s.now())
		}

		if err != nil {
			s.log.ErrorContext(ctx, "record kept certificate of parked domain", "domain", d, "err", err)
		}
	}
}

// chosenDomains checks that every chosen domain is one of the site's, once,
// and returns them in the site's order.
func chosenDomains(site store.Site, in []string) ([]string, error) {
	want := make(map[string]bool, len(in))

	for _, d := range in {
		d = strings.ToLower(strings.TrimSpace(d))
		if want[d] {
			return nil, fmt.Errorf("%w: %s is chosen twice", ErrInvalid, d)
		}

		want[d] = true
	}

	out := make([]string, 0, len(want))

	for _, d := range site.AllDomains() {
		if want[d] {
			out = append(out, d)
			delete(want, d)
		}
	}

	if len(want) > 0 {
		return nil, fmt.Errorf("%w: %s is not a domain of %s", ErrInvalid, slices.Sorted(maps.Keys(want))[0], site.Name)
	}

	return out, nil
}
