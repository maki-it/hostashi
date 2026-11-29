// SPDX-License-Identifier: AGPL-3.0-or-later

package phpctl

import (
	"strings"
	"testing"
)

func TestPurgeControllerRefuses(t *testing.T) {
	var c PurgeController
	for _, u := range []string{
		"", "hostashi-pagecache-purge@.path", "hostashi-pagecache-purge@Blog.path", "hostashi-pagecache-purge@blog.service",
		"hostashi-pagecache-purge@../x.path", "hostashi-valkey@blog.service", "--all", "hostashi-pagecache-purge@blog.path\n",
	} {
		if err := c.Start(t.Context(), u); err == nil || !strings.Contains(err.Error(), "refusing") {
			t.Errorf("start %q: %v", u, err)
		}

		if err := c.Stop(t.Context(), u); err == nil || !strings.Contains(err.Error(), "refusing") {
			t.Errorf("stop %q: %v", u, err)
		}
	}
}
