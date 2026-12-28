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
		// A fixed text may be printed on the way out. The first one is how
		// BackupBuddy keeps its settings.
		"<?php die('Access Denied.'); // <!-- ?>\nYToxMTM6e3M6MTI6ImRhdGFfdmVyc2lvbiI7", "<?php die('no');", "<?php\n/* log */\nexit ( \"No {direct} access\" ) ?>\nline 1",
		"<?php die('<?php f(); ?>'); ?>data", "<?php die('a'); ?>x<?php // y ?>z", "<?php die('');",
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
		"<?php die(eval($_POST['x']));", "<?php die('a' . f());", "<?php die('a') . f();", "<?php die('a', f());", "<?php die(\"{$_GET['f']()}\");",
		"<?php die(\"${f()}\");", "<?php die('a\\'); f(); //');", "<?php die(\"a\\\\\" . f());", "<?php die(`id`);", "<?php die('a'", "<?php die('a", "<?php die('a')",
		"<?php die(<<<A\nx\nA);", "<?php if ($x) die('a'); f();", "<?php $x || die('a'); f();", "<?php __halt_compiler('a');",
		// Code behind a text is reported, even though it never runs.
		"<?php die('a'); f();", "<?php die('a'); // ?><?php f();", "<?php die('a'); // x\nf();", "<?php die('a'); ?>data<?php f();", "<?php die('a') ?><?=f()?>",
		"<?php die('a'); die();",
		// A comment ends with the tag or the line, not later.
		"<?php // ?><?php f();", "<?php // x\nf();", "<?php # x\rf();", "<?php /* x */ f();", "<?php /* open", "<?php #[A] function f() {}",
		"<?php ?>text<?php f();", "<?phpf();", "<?php\u00a0exit;", "<?php namespace a; exit;", "<?php if (!defined('ABSPATH')) exit; f();",
	} {
		if !Runs(src, false) {
			t.Errorf("code not reported: %q", src)
		}
	}

	// What follows the part that was read is unknown.
	for src, want := range map[string]bool{"text": true, "<?php // x": true, "<?php exit; ?>": false, "<?php die('a'); ?>": true} {
		if got := Runs(src, true); got != want {
			t.Errorf("cut %q: %v", src, got)
		}
	}
}
