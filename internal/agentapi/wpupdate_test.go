// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"strings"
	"testing"
	"time"
)

func TestWPDumpName(t *testing.T) {
	n := WPDumpName(time.Date(2026, 11, 29, 10, 4, 5, 0, time.FixedZone("x", 3600)))
	if n != "20261129T090405Z-before-update.sql" || ValidateWPDumpName(n) != nil {
		t.Fatal(n)
	}

	if !WPDumpTime(n).Equal(time.Date(2026, 11, 29, 9, 4, 5, 0, time.UTC)) {
		t.Fatal(WPDumpTime(n))
	}

	for _, bad := range []string{"", "x.sql", "../20261129T090405Z-before-update.sql", "20261399T090405Z-before-update.sql", "20261129T090405Z-before-update.sql.gz", "20261129T090405Z-before-update.sql/"} {
		if ValidateWPDumpName(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestValidateWPUpdateList(t *testing.T) {
	for _, ok := range [][]string{nil, {"all"}, {"akismet", "hello"}} {
		if err := ValidateWPUpdateList(ok); err != nil {
			t.Errorf("%v: %v", ok, err)
		}
	}

	for _, bad := range [][]string{{"all", "hello"}, {"--all"}, {"a b"}, make([]string, MaxWPUpdateItems+1)} {
		if ValidateWPUpdateList(bad) == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestParseWPUpdateRows(t *testing.T) {
	out := "PHP Warning: x\n" +
		`[{"name":"akismet","old_version":"5.3","new_version":"5.4","status":"Updated"},{"name":"x/../y","status":"Updated"},{"name":"hello","old_version":"1.7","new_version":"1.7","status":"Error\u0007"}]` +
		"\nError: Only updated 1 of 2 plugins.\n"

	items, err := ParseWPUpdateRows(WPItemPlugin, []byte(out))
	if err != nil {
		t.Fatal(err)
	}

	if len(items) != 2 || items[0].Error != "" || items[0].NewVersion != "5.4" || items[1].Error != "Error" {
		t.Fatalf("%+v", items)
	}

	if _, err := ParseWPUpdateRows(WPItemPlugin, []byte("Error: no\n")); err == nil {
		t.Fatal("no rows accepted")
	}

	if got := LastWPCLIError([]byte(out)); got != "Only updated 1 of 2 plugins." {
		t.Fatal(got)
	}

	if got := LastWPCLIError([]byte("a\nlast line\n")); got != "last line" {
		t.Fatal(got)
	}
}

func TestWPUpdateResultChecked(t *testing.T) {
	r := WPUpdateResult{Dump: "../x.sql", Items: []WPUpdateItem{
		{Kind: WPItemCore, Name: "evil", OldVersion: "7.1.4", NewVersion: "7.1.5; rm"},
		{Kind: WPItemPlugin, Name: "../x"},
		{Kind: "shell", Name: "x"},
		{Kind: WPItemTheme, Name: "t", Error: strings.Repeat("e", 500) + "\x1b"},
	}}.Checked()

	if r.Dump != "" || len(r.Items) != 2 {
		t.Fatalf("%+v", r)
	}

	if r.Items[0].Name != "wordpress" || r.Items[0].NewVersion != "" {
		t.Fatalf("%+v", r.Items[0])
	}

	if n := len([]rune(r.Items[1].Error)); n != 201 || r.Failed() != 1 {
		t.Fatalf("error has %d characters", n)
	}
}
