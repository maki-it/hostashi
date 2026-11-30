// SPDX-License-Identifier: AGPL-3.0-or-later

package doctor

import (
	"slices"
	"strconv"
	"strings"
)

// maxUnits bounds how many failed units the summary names.
const maxUnits = 10

// Units reports the units systemd shows as failed (ADR-0083), such as a
// virus database update or a scan that ended with an error. Any failed
// unit is a warning: some, like a one-shot job, fail without harm to the
// sites, and the hint says how to look at it.
func Units(failed []string, err error) Check {
	const id = "system.units"

	if err != nil {
		return warnT(id, "units.error", "units.error.hint", P{"error": describe(err)})
	}

	if len(failed) == 0 {
		return okT(id, "units.ok", nil)
	}

	names := slices.Clone(failed)
	slices.Sort(names)

	list := strings.Join(names, ", ")
	if len(names) > maxUnits {
		more := strconv.Itoa(len(names) - maxUnits)
		list = strings.Join(names[:maxUnits], ", ")

		return warnT(id, "units.failed", "units.failed.hint", P{"units": list + " and " + more + " more", "units@de": list + " und " + more + " weitere"})
	}

	return warnT(id, "units.failed", "units.failed.hint", P{"units": list})
}
