// SPDX-License-Identifier: AGPL-3.0-or-later

package mail

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustHTML(t *testing.T, m Message) string {
	t.Helper()

	h, err := renderHTML(m)
	if err != nil {
		t.Fatal(err)
	}

	return h
}

func TestHTMLButtonAndFallback(t *testing.T) {
	m, _ := Invitation(English, "ada@example.com", "kim", "ada", "user", "https://panel.example.com/#/invite/x?a=1&b=2", "panel.example.com", at)
	h := mustHTML(t, m)

	for _, want := range []string{
		`<html lang="en"`,
		`<title>You are invited to Hostashi</title>`,
		`href="https://panel.example.com/#/invite/x?a=1&amp;b=2"`,
		`>Choose your password</a>`,
		"If the button does not work",
		"Sent by the Hostashi panel at panel.example.com.",
		"Your user name: ada (role user)",
	} {
		if !strings.Contains(h, want) {
			t.Errorf("missing %q", want)
		}
	}

	if strings.Count(h, "href=") != 1 {
		t.Errorf("want exactly one link:\n%s", h)
	}

	for _, bad := range []string{"<img", "src=", "url(", "@import", "http://", "<script"} {
		if strings.Contains(h, bad) {
			t.Errorf("html has %q", bad)
		}
	}
}

func TestHTMLGerman(t *testing.T) {
	m, _ := ResetLink(German, "ada@example.com", "kim", "ada", "https://panel.example.com/#/invite/x", "panel.example.com", at)
	h := mustHTML(t, m)

	for _, want := range []string{`<html lang="de"`, ">Neues Passwort wählen</a>", "Wenn der Button nicht funktioniert", "Gesendet von Hostashi"} {
		if !strings.Contains(h, want) {
			t.Errorf("missing %q", want)
		}
	}

	if strings.Contains(h, "If the button") {
		t.Error("English fallback in a German email")
	}
}

func TestHTMLOperationsDetailsButton(t *testing.T) {
	ev := OpsEvent{Template: "backup-failed", Subject: "Backup failed", Lines: []string{"The backup of example.com failed."}}
	m, _ := OperationsMail(English, "kim@example.com", "kim", "Backups", ev, "https://panel.example.com/#/backups", "panel.example.com")
	h := mustHTML(t, m)

	if !strings.Contains(h, `href="https://panel.example.com/#/backups"`) || !strings.Contains(h, ">Details in the panel</a>") {
		t.Errorf("no details button:\n%s", h)
	}
}

func TestHTMLEscapesValues(t *testing.T) {
	m, _, _ := AccountSecurity(English, "kim@example.com", `<b onmouseover="x">kim</b>`, "passkey-added", `<script>alert(1)</script>`, "192.0.2.1", "panel.example.com", at)
	h := mustHTML(t, m)

	if strings.Contains(h, "<script>") || strings.Contains(h, "<b onmouseover") {
		t.Errorf("value not escaped:\n%s", h)
	}

	if !strings.Contains(h, "&lt;script&gt;") {
		t.Errorf("escaped value missing:\n%s", h)
	}
}

func TestHTMLOnlyWebLinksBecomeButtons(t *testing.T) {
	for _, line := range []string{
		"javascript:alert(1)",
		"data:text/html,x",
		"https://user:pw@example.com/",
		"https://",
		"ftp://example.com/x",
		`https://example.com/"onclick="x`,
		"Open: javascript:alert(1)",
	} {
		h := mustHTML(t, Message{Subject: "s", Body: "Hello,\n\n" + line + "\n", Lang: English})
		if strings.Contains(h, "href=") {
			t.Errorf("%q became a link", line)
		}
	}
}

func TestHTMLLegacyMessageStaysPlain(t *testing.T) {
	if h := mustHTML(t, Message{Subject: "s", Body: "b"}); h != "" {
		t.Errorf("html for a message without a language: %q", h)
	}

	if h := mustHTML(t, Message{Subject: "s", Body: "b", Lang: "fr"}); !strings.Contains(h, `lang="en"`) {
		t.Error("unknown language should render English")
	}
}

func TestHTMLPreheaderSkipsGreeting(t *testing.T) {
	m, _ := ConfirmEmail(English, "kim@example.com", "kim", "https://panel.example.com/#/c/x", "panel.example.com", at)
	got := preheaderOf(blocksOf(strings.SplitN(m.Body, "\n-- \n", 2)[0], "x"))

	if !strings.HasPrefix(got, "please confirm") {
		t.Errorf("preheader %q", got)
	}
}

func TestBuildMultipartAlternative(t *testing.T) {
	c := Config{Host: "smtp.example.com", Port: 587, TLS: TLSStartTLS, From: "panel@example.com"}
	m, _ := ConfirmEmail(German, "kim@example.com", "kim", "https://panel.example.com/#/c/x", "panel.example.com", at)

	msg, err := build(c, m)
	if err != nil {
		t.Fatal(err)
	}

	var b bytes.Buffer
	if _, err := msg.WriteTo(&b); err != nil {
		t.Fatal(err)
	}

	raw := b.String()
	plain := strings.Index(raw, "Content-Type: text/plain")
	html := strings.Index(raw, "Content-Type: text/html")

	if !strings.Contains(raw, "multipart/alternative") || plain < 0 || html < plain {
		t.Errorf("want multipart/alternative with text first, then html:\n%.600s", raw)
	}

	legacy, err := build(c, Message{To: "kim@example.com", Subject: "s", Body: "b"})
	if err != nil {
		t.Fatal(err)
	}

	b.Reset()

	if _, err := legacy.WriteTo(&b); err != nil {
		t.Fatal(err)
	}

	if strings.Contains(b.String(), "text/html") {
		t.Error("message without a language got an html part")
	}
}

// TestHTMLPreview writes every email as HTML to $HOSTASHI_MAIL_PREVIEW, for
// looking at them in a browser. Skipped without the variable.
func TestHTMLPreview(t *testing.T) {
	dir := os.Getenv("HOSTASHI_MAIL_PREVIEW")
	if dir == "" {
		t.Skip("set HOSTASHI_MAIL_PREVIEW to a folder")
	}

	ops := OpsEvent{
		Template: "backup-failed", Subject: "Backup of example.com failed",
		Lines: []string{"The backup of example.com at 5 March 2026, 13:30 UTC failed.", "restic: repository is locked"},
		German: OpsText{
			Subject: "Backup von example.com fehlgeschlagen",
			Lines:   []string{"Das Backup von example.com am 5. März 2026, 13:30 UTC ist fehlgeschlagen.", "restic: repository is locked"},
		},
	}

	for _, l := range []Lang{English, German} {
		mails := accountMails(l)
		mails["operations"], _ = OperationsMail(l, "kim@example.com", "kim", map[Lang]string{English: "Backups", German: "Backups"}[l], ops, "https://panel.example.com/#/backups", "panel.example.com")

		for name, m := range accountMails(l, "Northwind Hosting", "#7a3cc8") {
			mails["brand-"+name] = m
		}

		for name, m := range mails {
			h := mustHTML(t, m)
			if err := os.WriteFile(filepath.Join(dir, string(l)+"-"+name+".html"), []byte(h), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestHTMLBrand(t *testing.T) {
	m, _ := Invitation(German, "ada@example.com", "kim", "ada", "user", "https://panel.example.com/#/invite/x", "panel.example.com", at)

	plain := mustHTML(t, m)
	for _, want := range []string{">H</td>", ">Hostashi</td>", "#ff6f61", "#1f6b55", "#5cbc9d"} {
		if !strings.Contains(plain, want) {
			t.Errorf("default look: missing %q", want)
		}
	}

	m.Name, m.Color = "ärzte & Co", "#7a3cc8"

	h := mustHTML(t, m)
	for _, want := range []string{
		">Ä</td>", ">ärzte &amp; Co</td>", "<title>Du bist zu ärzte &amp; Co eingeladen</title>", "Gesendet von ärzte &amp; Co auf panel.example.com.",
		`bgcolor="#7a3cc8"`, "background-color:#7a3cc8", "background-color: #a77edb !important",
	} {
		if !strings.Contains(h, want) {
			t.Errorf("own brand: missing %q", want)
		}
	}

	for _, bad := range []string{"Hostashi", Product, "#ff6f61", "#1f6b55", "#5cbc9d", "ZgotmplZ", "<img"} {
		if strings.Contains(h, bad) {
			t.Errorf("own brand: has %q", bad)
		}
	}

	// A color that is none never reaches the styles.
	m.Color = "red;background:url(https://example.com)"
	if h := mustHTML(t, m); strings.Contains(h, "red;") || !strings.Contains(h, "#1f6b55") {
		t.Error("bad color used")
	}
}
