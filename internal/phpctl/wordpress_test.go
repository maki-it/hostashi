// SPDX-License-Identifier: AGPL-3.0-or-later

package phpctl

import "testing"

func TestWPUnitNames(t *testing.T) {
	ctx := t.Context()
	c := WPController{}

	for _, u := range []string{"hostashi-wp@.service", "hostashi-wp@a.service", "hostashi-wp@blog.service.d", "hostashi-wp@../x.service", "hostashi-deploy@blog.service", "hostashi-wpcli-install.service", "hostashi-wp-task@.service", "hostashi-wp-tasks@blog.service", "hostashi-wp-task-x@blog.service", "hostashi-typo3@blog.service", "hostashi-typo3-task@.service"} {
		if err := c.StartNoBlock(ctx, u); err == nil {
			t.Errorf("%q accepted", u)
		}

		if _, err := c.Show(ctx, u, "ActiveState"); err == nil {
			t.Errorf("show %q accepted", u)
		}
	}

	if _, err := c.Show(ctx, "hostashi-wp@blog.service", "ExecStart"); err == nil {
		t.Error("property ExecStart accepted")
	}

	for _, u := range []string{"hostashi-wp@blog.service", "hostashi-wp-task@blog.service", "hostashi-typo3-task@blog.service"} {
		if !wpUnitRe.MatchString(u) {
			t.Errorf("%q refused", u)
		}
	}
}
