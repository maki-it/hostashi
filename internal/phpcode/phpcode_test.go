// SPDX-License-Identifier: AGPL-3.0-or-later

package phpcode

import "testing"

func TestRuns(t *testing.T) {
	for _, src := range []string{
		"", "just text", "<?php", "<?php\n", "<?php // ?>", "<?php\n// Silence is golden.\n", "<?PHP # quiet\n?>\n",
		"<?php /* a */ /* b */ ?><p>hi</p><?php // c",
		"<?php exit; ?>\n{\"a\":\"<?php system(1); ?>\"}",
		"<?php\n// created_on=1;\nexit(0);\n?>\ndata", "<?php die();", "<?php EXIT ( 0 ) ; evil();", "<?php exit ?>",
		"<?php __halt_compiler();\n{\"salt\":\"x\"}", "\ufeff<?php\n// Silence is golden.",
	} {
		if Runs(src, false) {
			t.Errorf("harmless file reported: %q", src)
		}
	}

	for _, src := range []string{
		"<?php eval($_POST['x']);", "<?=`id`?>", "<? system('id');", "<?xml version=\"1.0\"?>", "GIF89a<?php system($_GET[0]);",
		// An argument of exit runs before the script ends.
		"<?php exit(system($_GET['c']));", "<?php die($x);", "<?php exit(0) + f();", "<?php exit", "<?php exiting();", "<?php exit_now();",
		"<?php __halt_compiler;", "<?php __halt_compiler(1);",
		// A comment ends with the tag or the line, not later.
		"<?php // ?><?php f();", "<?php // x\nf();", "<?php # x\rf();", "<?php /* x */ f();", "<?php /* open", "<?php #[A] function f() {}",
		"<?php ?>text<?php f();", "<?phpf();", "<?php\u00a0exit;", "<?php namespace a; exit;", "<?php if (!defined('ABSPATH')) exit; f();",
	} {
		if !Runs(src, false) {
			t.Errorf("code not reported: %q", src)
		}
	}

	// What follows the part that was read is unknown.
	for src, want := range map[string]bool{"text": true, "<?php // x": true, "<?php exit; ?>": false} {
		if got := Runs(src, true); got != want {
			t.Errorf("cut %q: %v", src, got)
		}
	}
}
