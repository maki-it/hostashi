// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckNeverBan(t *testing.T) {
	for _, ok := range []string{
		"198.51.100.7", "203.0.113.0/24", "192.168.0.0/16", "10.20.0.0/16",
		"2001:db8::1", "2001:db8:1::/48", "2001:db8::/32",
	} {
		if _, err := CheckNeverBan(ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}

	for bad, why := range map[string]string{
		"":                "not an IP",
		"example.com":     "not an IP",
		"198.51.100.300":  "not an IP",
		"198.51.100.7 ":   "not an IP",
		"198.51.100.7/33": "not an IP",
		"0.0.0.0/0":       "too wide",
		"10.0.0.0/8":      "too wide",
		"198.51.0.0/15":   "too wide",
		"::/0":            "too wide",
		"2001:db8::/31":   "too wide",
		"127.0.0.1":       "loopback",
		"127.0.0.0/16":    "loopback",
		"::1":             "loopback",
		"169.254.1.1":     "link-local",
		"fe80::1":         "link-local",
		"fe80::1%eth0":    "not an IP",
		"239.1.2.3":       "multicast",
		"ff02::1":         "link-local",
		"ff05::1":         "multicast",
		"0.0.0.0":         "unspecified",
		"::":              "unspecified",
		"::ffff:1.2.3.4":  "not an IP",
	} {
		_, err := CheckNeverBan(bad)
		if !errors.Is(err, ErrNeverBanRejected) || !strings.Contains(err.Error(), why) {
			t.Errorf("%q: want %q, got %v", bad, why, err)
		}
	}
}

func TestValidateNeverBan(t *testing.T) {
	if err := ValidateNeverBan(nil); err != nil {
		t.Errorf("empty list: %v", err)
	}

	// The same range written twice is refused, also in another spelling.
	if err := ValidateNeverBan([]string{"203.0.113.0/24", "203.0.113.9/24"}); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("duplicate: %v", err)
	}

	if err := ValidateNeverBan([]string{"198.51.100.7", "198.51.100.7/32"}); err == nil {
		t.Error("duplicate single address accepted")
	}

	long := make([]string, MaxNeverBan+1)
	for i := range long {
		long[i] = "198.51.100." + string(rune('0'+i%10))
	}

	if err := ValidateNeverBan(long); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("too many: %v", err)
	}

	// web.apply refuses a bad list before anything is written.
	req := WebApplyRequest{NeverBan: []string{"0.0.0.0/0"}}
	if err := req.Validate(); !errors.Is(err, ErrNeverBanRejected) {
		t.Errorf("web.apply with 0.0.0.0/0: %v", err)
	}
}

func TestValidateNeverBanEntries(t *testing.T) {
	ok := []NeverBanEntry{{Address: "198.51.100.7", Note: "Büro Köln"}, {Address: "2001:db8:1::/48"}}
	if err := ValidateNeverBanEntries(ok); err != nil {
		t.Errorf("valid list: %v", err)
	}

	for name, list := range map[string][]NeverBanEntry{
		"long note":    {{Address: "198.51.100.7", Note: strings.Repeat("x", MaxNeverBanNote+1)}},
		"newline":      {{Address: "198.51.100.7", Note: "a\nignoreip = 0.0.0.0/0"}},
		"invalid utf8": {{Address: "198.51.100.7", Note: "\xff"}},
		"bad address":  {{Address: "0.0.0.0/0"}},
	} {
		if err := ValidateNeverBanEntries(list); !errors.Is(err, ErrNeverBanRejected) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if err := ValidateNeverBanEntries([]NeverBanEntry{{Address: "198.51.100.7", Note: strings.Repeat("ä", MaxNeverBanNote)}}); err != nil {
		t.Errorf("note counts characters, not bytes: %v", err)
	}
}

func TestCanonicalNeverBan(t *testing.T) {
	for in, want := range map[string]string{
		"198.51.100.7":      "198.51.100.7",
		"198.51.100.7/32":   "198.51.100.7",
		"203.0.113.9/24":    "203.0.113.0/24",
		"2001:DB8::1":       "2001:db8::1",
		"2001:db8:1:2::/48": "2001:db8:1::/48",
		"2001:db8::1/128":   "2001:db8::1",
	} {
		if got := CanonicalNeverBan(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}
