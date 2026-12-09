// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"strconv"
	"time"

	"github.com/maki-it/hostashi/internal/mail"
)

// mailLimitWindow is how long a site's limit is reported once.
const mailLimitWindow = 6 * time.Hour

// SiteMailOn is the email of ADR-0097 to admins when a site turns on
// sending email: an account that is not an admin may do that, and admins
// keep an eye on the server's reputation.
func SiteMailOn(site, by string, at time.Time) Event {
	lines := []string{
		"The site " + site + " turned on sending email (by " + by + "). Its PHP now sends email straight from this server.",
		"",
		"Check the site's DNS records on its Email tab. An admin can pause the site's email or change its limits there.",
	}
	de := []string{
		"die Site " + site + " hat den E-Mail-Versand eingeschaltet (von " + by + "). Ihr PHP verschickt jetzt E-Mails direkt von diesem Server.",
		"",
		"Prüf die DNS-Einträge der Site in ihrem E-Mail-Tab. Dort kann ein Admin den Versand der Site pausieren oder ihre Limits ändern.",
	}

	return Event{
		Category: Mail, Site: site, Key: "mail-on:" + site + ":" + strconv.FormatInt(at.Unix(), 10), Fragment: "sites/" + site + "/mail",
		Mail: mail.OpsEvent{
			Template: "site-mail-on", Subject: site + " turned on sending email", Lines: lines,
			German: mail.OpsText{Subject: site + " hat den E-Mail-Versand eingeschaltet", Lines: de},
		},
	}
}

// The sending limits a site can reach (sitemail.Limit).
const (
	MailLimitHour   = "hour"
	MailLimitDay    = "day"
	MailLimitServer = "server"
)

// SiteMailLimited is the email to admins when a site reached a sending
// limit of max recipients (kind MailLimitHour, MailLimitDay or
// MailLimitServer), at most once in six hours per site: a site that keeps
// hitting it may send spam.
func SiteMailLimited(site, kind string, limit int) Event {
	n := strconv.Itoa(limit)
	en, de := "its limit of "+n+" recipients per hour", "ihr Limit von "+n+" Empfängern pro Stunde"

	switch kind {
	case MailLimitDay:
		en, de = "its limit of "+n+" recipients in 24 hours", "ihr Limit von "+n+" Empfängern in 24 Stunden"
	case MailLimitServer:
		en, de = "the server's limit of "+n+" recipients per hour", "das Serverlimit von "+n+" Empfängern pro Stunde"
	}

	lines := []string{
		"The site " + site + " reached " + en + ". Further email is refused until there is room again.",
		"",
		"If the site sends spam, for example through a contact form, pause its email on its Email tab. If it needs more, raise its limits there.",
	}
	deLines := []string{
		"die Site " + site + " hat " + de + " erreicht. Weitere E-Mails werden abgelehnt, bis wieder Platz ist.",
		"",
		"Verschickt die Site Spam, etwa über ein Kontaktformular, pausier ihren Versand im E-Mail-Tab. Braucht sie mehr, erhöh dort ihre Limits.",
	}

	return Event{
		Category: Mail, Site: site, Key: "mail-limit:" + site, Window: mailLimitWindow, Fragment: "sites/" + site + "/mail",
		Mail: mail.OpsEvent{
			Template: "site-mail-limit", Subject: site + " reached its sending limit", Lines: lines,
			German: mail.OpsText{Subject: site + " hat das Versandlimit erreicht", Lines: deLines},
		},
	}
}
