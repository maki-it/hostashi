// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"encoding/json"
	"net/netip"
	"sort"
)

type clientIPKey struct{}

// WithClientIP returns ctx carrying the address of the request's client, so
// that every audit entry written while serving it records the address. A
// value that is not an IP address is dropped.
func WithClientIP(ctx context.Context, ip string) context.Context {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ctx
	}

	return context.WithValue(ctx, clientIPKey{}, a.Unmap().String())
}

// ClientIP returns the address WithClientIP put in ctx, or "".
func ClientIP(ctx context.Context) string {
	ip, _ := ctx.Value(clientIPKey{}).(string)

	return ip
}

type apiTokenKey struct{}

// AuditToken names the API token a request authenticated with.
type AuditToken struct {
	ID   int64
	Name string
}

// WithAPIToken returns ctx marking the work as done with an API token
// (ADR-0018), so that every audit entry written for it records "via":
// "token" and the token's name and id in its detail. A browser session
// leaves ctx unmarked.
func WithAPIToken(ctx context.Context, id int64, name string) context.Context {
	return context.WithValue(ctx, apiTokenKey{}, AuditToken{ID: id, Name: name})
}

// APITokenOf returns the token WithAPIToken put in ctx; ok is false for
// none.
func APITokenOf(ctx context.Context) (AuditToken, bool) {
	t, ok := ctx.Value(apiTokenKey{}).(AuditToken)

	return t, ok
}

type bulkKey struct{}

// BulkIDLen is the length of a bulk run's id: 16 random bytes in base64url
// without padding (ADR-0100).
const BulkIDLen = 22

// ValidBulkID reports whether id has the form of a bulk run's id.
func ValidBulkID(id string) bool {
	if len(id) != BulkIDLen {
		return false
	}

	for _, c := range id {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}

	return true
}

// WithBulk returns ctx marking the work as one item of a bulk action in the
// panel (ADR-0100), so that every audit entry written for it records the
// run's id as "bulk" in its detail. An id of the wrong form is dropped.
func WithBulk(ctx context.Context, id string) context.Context {
	if !ValidBulkID(id) {
		return ctx
	}

	return context.WithValue(ctx, bulkKey{}, id)
}

// BulkOf returns the id WithBulk put in ctx, or "".
func BulkOf(ctx context.Context) string {
	id, _ := ctx.Value(bulkKey{}).(string)

	return id
}

type mcpToolKey struct{}

// WithMCPTool returns ctx marking the work as a call of an MCP tool
// (ADR-0073), so that every audit entry written for it records "via": "mcp"
// and the tool's name in its detail.
func WithMCPTool(ctx context.Context, tool string) context.Context {
	return context.WithValue(ctx, mcpToolKey{}, tool)
}

// MCPTool returns the tool WithMCPTool put in ctx, or "".
func MCPTool(ctx context.Context) string {
	t, _ := ctx.Value(mcpToolKey{}).(string)

	return t
}

// Change is the old and new value of one field. A nil side means the field
// did not exist on that side.
type Change struct {
	Old *string `json:"old"`
	New *string `json:"new"`
}

// Diff maps a field to its change.
type Diff map[string]Change

// DiffOf compares two descriptions of the same object, as the audit details
// describe it, and returns the fields that differ. Equal maps give an empty
// diff. Neither map may hold secrets.
func DiffOf(before, after map[string]string) Diff {
	keys := make(map[string]bool, len(before)+len(after))
	for k := range before {
		keys[k] = true
	}

	for k := range after {
		keys[k] = true
	}

	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}

	sort.Strings(sorted)

	d := Diff{}

	for _, k := range sorted {
		o, okO := before[k]
		n, okN := after[k]

		if okO == okN && o == n {
			continue
		}

		var c Change
		if okO {
			c.Old = &o
		}

		if okN {
			c.New = &n
		}

		d[k] = c
	}

	return d
}

// FieldsOf describes a value for a diff by the fields of its JSON form:
// strings as they are, everything else as JSON. A value that does not encode
// to an object gives no fields. Only for values without secrets.
func FieldsOf(v any) map[string]string {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}

	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		return nil
	}

	out := make(map[string]string, len(m))

	for k, raw := range m {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			out[k] = s
		} else {
			out[k] = string(raw)
		}
	}

	return out
}
