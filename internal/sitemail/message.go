// SPDX-License-Identifier: AGPL-3.0-or-later

package sitemail

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
)

// MaxRecipients bounds the recipients of one message.
const MaxRecipients = 100

// field is one header field as the script wrote it, folded lines
// included, ending in CRLF.
type field struct {
	name string // as written
	raw  string
}

func (f field) is(name string) bool { return strings.EqualFold(f.name, name) }

// value is the unfolded value.
func (f field) value() string {
	_, v, _ := strings.Cut(f.raw, ":")
	v = strings.ReplaceAll(v, "\r\n", "")

	return strings.TrimSpace(v)
}

// crlf turns every line ending into CRLF.
func crlf(b []byte) []byte {
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))

	return bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n"))
}

var errHeader = errors.New("the message header is malformed")

// split cuts a CRLF message into its header fields and its body.
func split(msg []byte) ([]field, []byte, error) {
	head, body, ok := bytes.Cut(msg, []byte("\r\n\r\n"))
	if !ok {
		// A message without a body.
		head, body = bytes.TrimSuffix(msg, []byte("\r\n")), nil
	}

	var fields []field

	for _, line := range strings.Split(string(head), "\r\n") {
		if line == "" {
			continue
		}

		if line[0] == ' ' || line[0] == '\t' {
			if len(fields) == 0 {
				return nil, nil, errHeader
			}

			fields[len(fields)-1].raw += line + "\r\n"

			continue
		}

		name, _, ok := strings.Cut(line, ":")
		if !ok || name == "" || strings.ContainsAny(name, " \t") {
			return nil, nil, errHeader
		}

		fields = append(fields, field{name: name, raw: line + "\r\n"})
	}

	return fields, body, nil
}

// Prepared is a message ready for Postfix.
type Prepared struct {
	// Envelope is the envelope sender, the From address.
	Envelope string
	// Domain is the From address's domain, the DKIM domain.
	Domain     string
	Recipients []string
	MessageID  string
	// Data is the message with CRLF line endings, not signed yet.
	Data []byte
}

func domainOf(addr string) string {
	at := strings.LastIndexByte(addr, '@')
	if at < 0 {
		return ""
	}

	return strings.ToLower(addr[at+1:])
}

// Prepare checks a site's message and sets its sender (ADR-0097 point 7):
// a From on one of the site's domains stays, any other becomes the site's
// sender with the script's name, and the script's address moves to
// Reply-To. Bcc is removed; Message-ID and Date are added when missing.
func Prepare(msg []byte, a Args, domains []string, sender string, now time.Time) (Prepared, error) {
	fields, body, err := split(crlf(msg))
	if err != nil {
		return Prepared{}, err
	}

	own := map[string]bool{}
	for _, d := range domains {
		own[strings.ToLower(d)] = true
	}

	if !own[domainOf(sender)] {
		return Prepared{}, fmt.Errorf("the sender %s is not on a domain of the site", sender)
	}

	var (
		rcpts    []string
		seen     = map[string]bool{}
		from     *mail.Address
		hasReply bool
		msgID    string
		hasDate  bool
		kept     []field
	)

	add := func(list string) error {
		addrs, err := mail.ParseAddressList(list)
		if err != nil {
			return fmt.Errorf("a recipient is malformed: %w", err)
		}

		for _, ad := range addrs {
			k := strings.ToLower(ad.Address)
			if !seen[k] {
				seen[k] = true

				rcpts = append(rcpts, ad.Address)
			}
		}

		return nil
	}

	for _, f := range fields {
		switch {
		case f.is("From"):
			if from != nil {
				return Prepared{}, errors.New("more than one From")
			}

			addrs, err := mail.ParseAddressList(f.value())
			if err != nil || len(addrs) != 1 {
				return Prepared{}, errors.New("the From address is malformed")
			}

			from = addrs[0]

			continue
		case f.is("Sender"), f.is("Return-Path"):
			// Postfix sets Return-Path; Sender would name a foreign address.
			continue
		case f.is("Reply-To"):
			hasReply = true
		case f.is("Message-ID"):
			msgID = f.value()
		case f.is("Date"):
			hasDate = true
		case f.is("To"), f.is("Cc"), f.is("Bcc"):
			if a.Headers {
				if err := add(f.value()); err != nil {
					return Prepared{}, err
				}
			}

			if f.is("Bcc") {
				continue
			}
		}

		kept = append(kept, f)
	}

	for _, r := range a.Recipients {
		if err := add(r); err != nil {
			return Prepared{}, err
		}
	}

	if len(rcpts) == 0 {
		return Prepared{}, errors.New("the message has no recipients")
	}

	if len(rcpts) > MaxRecipients {
		return Prepared{}, fmt.Errorf("more than %d recipients", MaxRecipients)
	}

	var head []string

	switch {
	case from == nil:
		from = &mail.Address{Address: sender}
	case !own[domainOf(from.Address)]:
		if !hasReply {
			head = append(head, "Reply-To: "+(&mail.Address{Address: from.Address}).String()+"\r\n")
		}

		from = &mail.Address{Name: from.Name, Address: sender}
	}

	head = append(head, "From: "+from.String()+"\r\n")

	if msgID == "" {
		var r [12]byte
		if _, err := rand.Read(r[:]); err != nil {
			return Prepared{}, err
		}

		msgID = "<" + hex.EncodeToString(r[:]) + "@" + domainOf(from.Address) + ">"
		head = append(head, "Message-ID: "+msgID+"\r\n")
	}

	if !hasDate {
		head = append(head, "Date: "+now.Format(time.RFC1123Z)+"\r\n")
	}

	var b bytes.Buffer

	for _, h := range head {
		b.WriteString(h)
	}

	for _, f := range kept {
		b.WriteString(f.raw)
	}

	b.WriteString("\r\n")
	b.Write(body)

	return Prepared{
		Envelope: from.Address, Domain: domainOf(from.Address), Recipients: rcpts,
		MessageID: msgID, Data: b.Bytes(),
	}, nil
}
