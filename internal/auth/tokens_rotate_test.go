// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func boolPtr(b bool) *bool { return &b }

func TestRotateTokenKeepsSettingsAndEndsTheOldSecret(t *testing.T) {
	e := tokenEnv(t)
	ctx := context.Background()

	old := e.newToken(t, TokenRequest{Name: "deploy", Scopes: []string{"sites:read", "sites:write"}, Days: 30})

	if _, err := e.svc.AuthenticateToken(ctx, old.Secret, "192.0.2.1"); err != nil {
		t.Fatal(err)
	}

	e.clk.t = e.clk.t.Add(10 * 24 * time.Hour)

	nt, err := e.svc.RotateToken(ctx, 1, old.Token.ID, RotateRequest{}, "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}

	if nt.Secret == old.Secret || !strings.HasPrefix(nt.Secret, TokenPrefix+nt.Token.Prefix) {
		t.Fatalf("secret %q, old %q, prefix %q", nt.Secret, old.Secret, nt.Token.Prefix)
	}

	if nt.Token.ID != old.Token.ID || nt.Token.Name != "deploy" || !slices.Equal(nt.Token.Scopes, old.Token.Scopes) || nt.Token.Sites != nil {
		t.Fatalf("settings changed: %+v", nt.Token)
	}

	// The lifetime of 30 days starts again from now.
	want := e.clk.now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Second)
	if nt.Token.ExpiresAt == nil || !nt.Token.ExpiresAt.Equal(want) {
		t.Fatalf("expires %v, want %v", nt.Token.ExpiresAt, want)
	}

	if nt.Token.LastUsedAt != nil || nt.Token.LastUsedIP != "" {
		t.Fatalf("last use kept: %v %q", nt.Token.LastUsedAt, nt.Token.LastUsedIP)
	}

	if _, err := e.svc.AuthenticateToken(ctx, old.Secret, "192.0.2.1"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("old secret still works: %v", err)
	}

	if p, err := e.svc.AuthenticateToken(ctx, nt.Secret, "192.0.2.1"); err != nil || p.TokenID != old.Token.ID {
		t.Fatalf("new secret: %+v %v", p, err)
	}

	var n int
	if err := e.st.RawCount(ctx, `SELECT count(*) FROM audit_log WHERE action = 'token.rotate' AND detail LIKE ?`, "%192.0.2.9%", &n); err != nil || n != 1 {
		t.Fatalf("audit entries: %d %v", n, err)
	}

	if err := e.st.RawCount(ctx, `SELECT count(*) FROM audit_log WHERE detail LIKE ?`, "%"+nt.Secret[len(TokenPrefix):]+"%", &n); err != nil || n != 0 {
		t.Fatalf("secret in audit log: %d %v", n, err)
	}

	if list, _ := e.svc.ListTokens(ctx, 1); len(list) != 1 {
		t.Fatalf("rotation made a second token: %d", len(list))
	}
}

func TestRotateExpiredAndUnlimitedTokens(t *testing.T) {
	e := tokenEnv(t)
	ctx := context.Background()

	short := e.newToken(t, TokenRequest{Days: 1})
	forever := e.newToken(t, TokenRequest{Unlimited: true})

	e.clk.t = e.clk.t.Add(48 * time.Hour)

	nt, err := e.svc.RotateToken(ctx, 1, short.Token.ID, RotateRequest{}, "")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := e.svc.AuthenticateToken(ctx, nt.Secret, "192.0.2.1"); err != nil {
		t.Fatalf("rotated expired token: %v", err)
	}

	if nt.Token.ExpiresAt == nil || nt.Token.ExpiresAt.Sub(e.clk.now()) > 24*time.Hour+time.Second {
		t.Fatalf("lifetime of one day not kept: %v", nt.Token.ExpiresAt)
	}

	// An unlimited token stays unlimited unless asked otherwise.
	nf, err := e.svc.RotateToken(ctx, 1, forever.Token.ID, RotateRequest{}, "")
	if err != nil || nf.Token.ExpiresAt != nil {
		t.Fatalf("%+v %v", nf.Token, err)
	}

	nf, err = e.svc.RotateToken(ctx, 1, forever.Token.ID, RotateRequest{Unlimited: boolPtr(false), Days: 7}, "")
	if err != nil || nf.Token.ExpiresAt == nil || nf.Token.ExpiresAt.Sub(e.clk.now()) > 7*24*time.Hour+time.Second {
		t.Fatalf("%+v %v", nf.Token, err)
	}

	// Without days, a token that becomes limited gets the default lifetime.
	nf, err = e.svc.RotateToken(ctx, 1, forever.Token.ID, RotateRequest{Unlimited: boolPtr(true)}, "")
	if err != nil || nf.Token.ExpiresAt != nil {
		t.Fatalf("back to unlimited: %+v %v", nf.Token, err)
	}

	nf, err = e.svc.RotateToken(ctx, 1, forever.Token.ID, RotateRequest{Unlimited: boolPtr(false)}, "")
	if err != nil || nf.Token.ExpiresAt == nil || nf.Token.ExpiresAt.Sub(e.clk.now()) < 364*24*time.Hour {
		t.Fatalf("default lifetime: %+v %v", nf.Token, err)
	}
}

func TestRotateTokenChangesScopesWithinTheRole(t *testing.T) {
	e := tokenEnv(t)
	ctx := context.Background()

	old := e.newToken(t, TokenRequest{Scopes: []string{"sites:read"}})
	admin := e.newToken(t, TokenRequest{Scopes: []string{"firewall:write"}})

	nt, err := e.svc.RotateToken(ctx, 1, old.Token.ID, RotateRequest{Scopes: []string{"sites:write", "backups:read", "sites:write"}}, "")
	if err != nil || !slices.Equal(nt.Token.Scopes, []string{"backups:read", "sites:write"}) {
		t.Fatalf("%v %v", nt.Token.Scopes, err)
	}

	var n int
	if err := e.st.RawCount(ctx, `SELECT count(*) FROM audit_log WHERE action = 'token.rotate' AND detail LIKE ?`, "%previousScopes%sites:read%", &n); err != nil || n != 1 {
		t.Fatalf("audit without previous scopes: %d %v", n, err)
	}

	// A user cannot give a token a scope only admins have, and a failed
	// rotation leaves the secret working.
	if err := e.st.RawExec(ctx, `UPDATE users SET role = 'user' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}

	for _, req := range []RotateRequest{
		{Scopes: []string{"firewall:write"}},
		{Scopes: []string{}},
		{Scopes: []string{"nope:read"}},
		{Days: 366},
		{Days: 30, Unlimited: boolPtr(true)},
		{SetSites: true, Sites: []string{}},
		{SetSites: true, Sites: []string{"not-mine"}},
	} {
		if _, err := e.svc.RotateToken(ctx, 1, old.Token.ID, req, ""); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%+v: got %v", req, err)
		}
	}

	// Scopes the role still has are kept; a kept scope the role lost is
	// refused, and the token keeps its secret.
	if _, err := e.svc.RotateToken(ctx, 1, old.Token.ID, RotateRequest{}, ""); err != nil {
		t.Fatalf("user scopes kept: %v", err)
	}

	if _, err := e.svc.RotateToken(ctx, 1, admin.Token.ID, RotateRequest{}, ""); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("lost scope kept: %v", err)
	}

	if _, err := e.svc.AuthenticateToken(ctx, admin.Secret, "192.0.2.1"); err != nil {
		t.Fatalf("failed rotation broke the token: %v", err)
	}
}

func TestRotateRefusesRevokedAndForeignTokens(t *testing.T) {
	e := tokenEnv(t)
	ctx := context.Background()

	if err := e.st.RawExec(ctx, `INSERT INTO users (id, username) VALUES (2, 'other')`); err != nil {
		t.Fatal(err)
	}

	nt := e.newToken(t, TokenRequest{})

	if _, err := e.svc.RotateToken(ctx, 2, nt.Token.ID, RotateRequest{}, ""); !errors.Is(err, ErrTokenNotFound) {
		t.Fatalf("other user rotated it: %v", err)
	}

	if _, err := e.svc.RotateToken(ctx, 1, 999, RotateRequest{}, ""); !errors.Is(err, ErrTokenNotFound) {
		t.Fatalf("unknown id: %v", err)
	}

	if _, err := e.svc.AuthenticateToken(ctx, nt.Secret, "192.0.2.1"); err != nil {
		t.Fatalf("token broken by foreign rotate: %v", err)
	}

	if err := e.svc.RevokeToken(ctx, 1, nt.Token.ID, ""); err != nil {
		t.Fatal(err)
	}

	if _, err := e.svc.RotateToken(ctx, 1, nt.Token.ID, RotateRequest{}, ""); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("revoked token rotated: %v", err)
	}
}

func TestKeptDays(t *testing.T) {
	e := tokenEnv(t)

	for _, days := range []int{1, 30, 90, 365} {
		nt := e.newToken(t, TokenRequest{Days: days})
		if got := keptDays(nt.Token); got != days {
			t.Errorf("%d days kept as %d", days, got)
		}
	}
}
