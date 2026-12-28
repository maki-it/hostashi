// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"strconv"

	"github.com/maki-it/hostashi/internal/mail"
	"github.com/maki-it/hostashi/internal/store"
)

// MoveFailed is the email of ADR-0082 for a move of a site to another
// storage pool that failed, or whose switch is being reverted. It goes to
// the admins who keep disk emails on (a move is server work, like the
// pool settings); each move and state is reported once.
func MoveFailed(site string, m store.SiteMove) Event {
	reverting := m.Phase == store.MoveReverting

	lines := []string{"moving the site " + site + " from the storage pool " + m.FromPool + " to " + m.ToPool + " failed.", ""}
	de := []string{"der Umzug der Site " + site + " vom Storage-Pool " + m.FromPool + " nach " + m.ToPool + " ist fehlgeschlagen.", ""}

	if m.Error != "" {
		lines = append(lines, "Error: "+firstLine(m.Error), "")
		de = append(de, "Fehler: "+firstLine(m.Error), "")
	}

	switch {
	case reverting:
		lines = append(lines, mail.Product+" switches the site back to its old home on "+m.FromPool+". It stays in maintenance until that worked; the site's page shows the state.")
		de = append(de, mail.Product+" schaltet die Site auf ihr altes Verzeichnis auf "+m.FromPool+" zurück. Bis das geklappt hat, bleibt sie im Wartungsmodus; die Seite der Site zeigt den Stand.")
	default:
		lines = append(lines, "The site runs from its home on "+m.FromPool+" as before. You can start the move again.")
		de = append(de, "Die Site läuft wie vorher aus ihrem Verzeichnis auf "+m.FromPool+". Du kannst den Umzug erneut starten.")
	}

	key := "move-failed:" + site + ":" + strconv.FormatInt(m.StartedAt.Unix(), 10) + ":" + m.Phase

	return Event{
		Category: Disk, Key: key, Fragment: "sites/" + site,
		Mail: mail.OpsEvent{
			Template: "move-failed", Subject: "Moving " + site + " to " + m.ToPool + " failed", Lines: lines,
			German: mail.OpsText{Subject: "Umzug von " + site + " nach " + m.ToPool + " fehlgeschlagen", Lines: de},
		},
	}
}
