// SPDX-License-Identifier: AGPL-3.0-or-later

package sitemail

import "strings"

// Args is what the panel takes from a sendmail command line that
// CheckSendmailArgs accepted.
type Args struct {
	// Headers: -t, the recipients come from To, Cc and Bcc as well.
	Headers bool
	// Recipients are the addresses on the command line.
	Recipients []string
}

// ParseArgs reads an accepted command line. -f, -r and -F are ignored:
// the panel picks the sender itself (ADR-0097 point 7).
func ParseArgs(args []string) (Args, error) {
	if err := CheckSendmailArgs(args); err != nil {
		return Args{}, err
	}

	var out Args

	for i := 0; i < len(args); i++ {
		a := args[i]

		switch {
		case a == "--":
			out.Recipients = append(out.Recipients, args[i+1:]...)

			return out, nil
		case a == "-t":
			out.Headers = true
		case a == "-i", a == "-oi":
		case a == "-f", a == "-r", a == "-F":
			i++
		case strings.HasPrefix(a, "-"):
		default:
			out.Recipients = append(out.Recipients, a)
		}
	}

	return out, nil
}
