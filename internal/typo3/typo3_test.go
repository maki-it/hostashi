// SPDX-License-Identifier: AGPL-3.0-or-later

package typo3

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

const versionPHP = `<?php
declare(strict_types=1);
namespace TYPO3\CMS\Core\Information;
class Typo3Version
{
    protected const VERSION = '13.4.42';
    protected const BRANCH = '13.4';
}
`

func write(t *testing.T, name, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFind(t *testing.T) {
	composer := Project{Mode: agentapi.TYPO3Composer, Version: "13.4.42"}

	for _, tc := range []struct {
		name, webDir string
		files        map[string]string
		want         Project
		ok           bool
	}{
		{name: "empty", webDir: "public"},
		{name: "wordpress", files: map[string]string{"htdocs/wp-config.php": "<?php"}},
		{
			name: "composer", webDir: "public", ok: true, want: Project{Dir: "htdocs", Mode: composer.Mode, Version: composer.Version, Scheduler: true},
			files: map[string]string{
				"htdocs/vendor/typo3/cms-core/" + versionFile:          versionPHP,
				"htdocs/vendor/typo3/cms-scheduler/composer.json":      "{}",
				"htdocs/public/typo3/sysext/core/" + versionFile + "x": "",
			},
		},
		{
			name: "composer in a subfolder", webDir: "app/web", ok: true, want: Project{Dir: "htdocs/app", Mode: composer.Mode, Version: composer.Version},
			files: map[string]string{"htdocs/app/vendor/typo3/cms-core/" + versionFile: versionPHP},
		},
		{
			name: "classic", ok: true, want: Project{Dir: "htdocs", Mode: agentapi.TYPO3Classic, Version: "12.4.10", Scheduler: true},
			files: map[string]string{
				"htdocs/typo3/sysext/core/" + versionFile:     strings.ReplaceAll(versionPHP, "13.4.42", "12.4.10"),
				"htdocs/typo3/sysext/scheduler/composer.json": "{}",
				"htdocs/typo3conf/PackageStates.php":          "<?php\nreturn [\n    'packages' => [\n        'scheduler' => [\n",
			},
		},
		{
			name: "classic with an inactive scheduler", ok: true, want: Project{Dir: "htdocs", Mode: agentapi.TYPO3Classic, Version: "13.4.42"},
			files: map[string]string{
				"htdocs/typo3/sysext/core/" + versionFile:     versionPHP,
				"htdocs/typo3/sysext/scheduler/composer.json": "{}",
				"htdocs/typo3conf/PackageStates.php":          "<?php\nreturn [\n    'packages' => [\n        'core' => [\n",
			},
		},
		{
			name: "classic locked", ok: true, want: Project{Dir: "htdocs", Mode: agentapi.TYPO3Classic, Version: "13.4.42", Locked: true},
			files: map[string]string{"htdocs/typo3/sysext/core/" + versionFile: versionPHP, "htdocs/typo3conf/LOCK_BACKEND": ""},
		},
		{
			name: "composer locked", webDir: "public", ok: true, want: Project{Dir: "htdocs", Mode: composer.Mode, Version: composer.Version, Locked: true},
			files: map[string]string{"htdocs/vendor/typo3/cms-core/" + versionFile: versionPHP, "htdocs/var/lock/LOCK_BACKEND": ""},
		},
		{
			name: "composer locked, TYPO3 12", webDir: "public", ok: true, want: Project{Dir: "htdocs", Mode: composer.Mode, Version: composer.Version, Locked: true},
			files: map[string]string{"htdocs/vendor/typo3/cms-core/" + versionFile: versionPHP, "htdocs/public/typo3conf/LOCK_BACKEND": ""},
		},
		{
			name: "own lock file", webDir: "public", ok: true, want: Project{Dir: "htdocs", Mode: composer.Mode, Version: composer.Version, Locked: true},
			files: map[string]string{
				"htdocs/vendor/typo3/cms-core/" + versionFile: versionPHP, "htdocs/shared/lock": "",
				"htdocs/config/system/settings.php": "<?php return ['BE' => ['lockBackendFile' => 'shared/lock']];",
			},
		},
		{
			name: "own lock file outside the home", webDir: "public", ok: true, want: Project{Dir: "htdocs", Mode: composer.Mode, Version: composer.Version},
			files: map[string]string{
				"htdocs/vendor/typo3/cms-core/" + versionFile: versionPHP,
				"htdocs/config/system/settings.php":           "<?php return ['BE' => ['lockBackendFile' => '../../../../../etc/passwd']];",
			},
		},
		{
			name: "classic below a document root", webDir: "site", ok: true, want: Project{Dir: "htdocs/site", Mode: agentapi.TYPO3Classic, Version: "13.4.42"},
			files: map[string]string{"htdocs/site/typo3/sysext/core/" + versionFile: versionPHP},
		},
		{
			name: "no version file", ok: true, want: Project{Dir: "htdocs", Mode: agentapi.TYPO3Classic},
			files: map[string]string{"htdocs/typo3/sysext/core/ext_emconf.php": ""},
		},
		{
			name: "typed constant", ok: true, want: Project{Dir: "htdocs", Mode: agentapi.TYPO3Classic, Version: "14.3.1"},
			files: map[string]string{"htdocs/typo3/sysext/core/" + versionFile: "final protected const string VERSION = '14.3.1';"},
		},
		{
			name: "development version", ok: true, want: Project{Dir: "htdocs", Mode: agentapi.TYPO3Classic},
			files: map[string]string{"htdocs/typo3/sysext/core/" + versionFile: "const VERSION = '14.4.0-dev';"},
		},
		{
			name: "version behind the size limit", ok: true, want: Project{Dir: "htdocs", Mode: agentapi.TYPO3Classic},
			files: map[string]string{"htdocs/typo3/sysext/core/" + versionFile: strings.Repeat("\n", maxVersionFile) + versionPHP},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			for n, c := range tc.files {
				write(t, filepath.Join(home, n), c)
			}

			got, ok := Find(home, tc.webDir)
			if ok != tc.ok || got != tc.want {
				t.Errorf("Find = %+v, %v; want %+v, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

// A link out of the home shows nothing of what is there; a link inside it
// works, as Git deploy uses one for the live release.
func TestFindLinks(t *testing.T) {
	outside, home := t.TempDir(), t.TempDir()
	write(t, filepath.Join(outside, "vendor/typo3/cms-core", versionFile), versionPHP)

	if err := os.Symlink(outside, filepath.Join(home, "htdocs")); err != nil {
		t.Fatal(err)
	}

	if p, ok := Find(home, "public"); ok {
		t.Errorf("followed a link out of the home: %+v", p)
	}

	home = t.TempDir()
	write(t, filepath.Join(home, ".deploy/releases/7/vendor/typo3/cms-core", versionFile), versionPHP)

	if err := os.Symlink(".deploy/releases/7", filepath.Join(home, "htdocs")); err != nil {
		t.Fatal(err)
	}

	if p, ok := Find(home, "public"); !ok || p.Version != "13.4.42" {
		t.Errorf("link inside the home: %+v, %v", p, ok)
	}
}

func TestFindFIFO(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "htdocs/typo3/sysext/core/Classes/Information")

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := syscall.Mkfifo(filepath.Join(dir, "Typo3Version.php"), 0o600); err != nil {
		t.Fatal(err)
	}

	if p, ok := Find(home, ""); !ok || p.Version != "" {
		t.Errorf("Find = %+v, %v", p, ok)
	}
}
