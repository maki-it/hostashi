// SPDX-License-Identifier: AGPL-3.0-or-later

package scan

import (
	"errors"
	"io/fs"
	"reflect"
	"testing"
)

func TestWordPressDB(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, src string
		want      []appDB
	}{
		{"plain", `<?php
define( 'DB_NAME', 'shop_wp' );
define( 'DB_USER', 'shop' );
define( 'DB_PASSWORD', 's3cr3t' );
define( 'DB_HOST', 'localhost' );`, []appDB{{name: "shop_wp", host: "localhost", known: true}}},
		{"double quotes and port", `<?php define("DB_NAME", "Shop-DB"); define("DB_HOST", "127.0.0.1:3306");`, []appDB{{name: "Shop-DB", host: "127.0.0.1:3306", known: true}}},
		{"commented out first", `<?php
// define('DB_NAME', 'old');
# define('DB_NAME', 'older');
/* define('DB_NAME', 'oldest'); */
define('DB_NAME', 'current');`, []appDB{{name: "current", known: true}}},
		{"first define wins", `<?php define('DB_NAME', 'a'); define('DB_NAME', 'b');`, []appDB{{name: "a", known: true}}},
		{"from environment", `<?php define('DB_NAME', getenv('WORDPRESS_DB_NAME') ?: 'wp');`, []appDB{{}}},
		{"concatenated", `<?php define('DB_NAME', 'wp_' . 'live');`, []appDB{{}}},
		{"interpolated", `<?php define('DB_NAME', "wp_$env");`, []appDB{{}}},
		{"escaped quote", `<?php define('DB_NAME', 'it\'s');`, []appDB{{name: "it's", known: true}}},
		{"no DB_NAME", `<?php define('WP_DEBUG', false);`, nil},
		{"not php", `define('DB_NAME', 'x');`, nil},
		{"truncated", `<?php define('DB_NAME', 'x`, []appDB{{}}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			if got := wordpressDB(c.src); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

const typo3Settings = `<?php
return [
    'BE' => [
        'debug' => false,
        'passwordHashing' => ['className' => 'TYPO3\\CMS\\Core\\Crypto\\PasswordHashing\\Argon2iPasswordHash', 'options' => []],
    ],
    'DB' => [
        'Connections' => [
            'Logs' => [
                'dbname' => 'typo3_logs',
                'driver' => 'mysqli',
                'host' => 'localhost',
            ],
            'Default' => [
                'charset' => 'utf8mb4',
                'dbname' => 'typo3_live',
                'driver' => 'mysqli',
                'host' => '127.0.0.1',
                'password' => 'secret',
                'port' => 3306,
                'tableoptions' => ['charset' => 'utf8mb4', 'collate' => 'utf8mb4_unicode_ci'],
                'user' => 'typo3',
            ],
        ],
    ],
    'SYS' => ['sitename' => 'Example'],
];
`

func TestTYPO3DB(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, main, extra string
		want              []appDB
	}{
		{"settings.php, Default first", typo3Settings, "", []appDB{
			{name: "typo3_live", host: "127.0.0.1", port: "3306", known: true},
			{name: "typo3_logs", host: "localhost", known: true},
		}},
		{"LocalConfiguration with array()", `<?php
return array(
    'DB' => array(
        'Connections' => array(
            'Default' => array(
                'dbname' => 'old_typo3',
                'host' => 'localhost',
                'password' => 'x',
                'user' => 'old',
            ),
        ),
    ),
);`, "", []appDB{{name: "old_typo3", host: "localhost", known: true}}},
		{"TYPO3 8 layout", `<?php return ['DB' => ['database' => 't3', 'host' => 'localhost', 'username' => 'u']];`, "", []appDB{{name: "t3", host: "localhost", known: true}}},
		{"additional.php sets the name", typo3Settings, `<?php
$GLOBALS['TYPO3_CONF_VARS']['DB']['Connections']['Default']['dbname'] = 'typo3_override';
$GLOBALS['TYPO3_CONF_VARS']['SYS']['displayErrors'] = 1;`, []appDB{
			{name: "typo3_override", host: "127.0.0.1", port: "3306", known: true},
			{name: "typo3_logs", host: "localhost", known: true},
		}},
		{"additional.php from environment", typo3Settings, `<?php
$GLOBALS['TYPO3_CONF_VARS']['DB']['Connections']['Default']['dbname'] = getenv('TYPO3_DB');`, []appDB{
			{host: "127.0.0.1", port: "3306"},
			{name: "typo3_logs", host: "localhost", known: true},
		}},
		{"additional.php array_replace_recursive", typo3Settings, `<?php
$GLOBALS['TYPO3_CONF_VARS'] = array_replace_recursive(
    $GLOBALS['TYPO3_CONF_VARS'],
    ['DB' => ['Connections' => ['Default' => ['dbname' => 'merged', 'host' => 'db.example.net']]]]
);`, []appDB{
			{name: "merged", host: "db.example.net", port: "3306", known: true},
			{name: "typo3_logs", host: "localhost", known: true},
		}},
		{"connection replaced by a whole array", typo3Settings, `<?php
$GLOBALS['TYPO3_CONF_VARS']['DB']['Connections']['Default'] = ['dbname' => 'whole', 'driver' => 'mysqli'];`, []appDB{
			{name: "whole", host: "127.0.0.1", port: "3306", known: true},
			{name: "typo3_logs", host: "localhost", known: true},
		}},
		{"PostgreSQL skipped", `<?php return ['DB' => ['Connections' => ['Default' => ['dbname' => 'pg', 'driver' => 'pdo_pgsql']]]];`, "", nil},
		{"no DB", `<?php return ['SYS' => ['sitename' => 'x']];`, "", nil},
		{"broken", `<?php return ['DB' => ['Connections' => ['Default' => ['dbname' => 'x',`, "", nil},
		{"not an array", `<?php return include __DIR__ . '/other.php';`, "", nil},
		{"unknown connections", `<?php return ['DB' => ['Connections' => getConnections()]];`, "", []appDB{{}}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			if got := typo3DB(c.main, c.extra); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestEnvDB(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, env, local string
		want             []appDB
	}{
		{
			"Laravel", "APP_NAME=Shop\nDB_CONNECTION=mysql\nDB_HOST=127.0.0.1\nDB_PORT=3306\nDB_DATABASE=laravel_shop\nDB_USERNAME=shop\nDB_PASSWORD=\"p#ss\"\n", "",
			[]appDB{{name: "laravel_shop", host: "127.0.0.1", port: "3306", known: true}},
		},
		{"Laravel sqlite", "DB_CONNECTION=sqlite\nDB_DATABASE=/home/x/db.sqlite\n", "", nil},
		{"Laravel without connection", "DB_DATABASE='app' # main\n", "", []appDB{{name: "app", known: true}}},
		{
			"Symfony", "DATABASE_URL=\"mysql://app:pw@127.0.0.1:3306/sf_app?serverVersion=10.11.2-MariaDB&charset=utf8mb4\"\n", "",
			[]appDB{{name: "sf_app", host: "127.0.0.1", port: "3306", known: true}},
		},
		{
			".env.local wins", "DATABASE_URL=mysql://a:b@localhost/dev\n", "DATABASE_URL=mysql://a:b@localhost/prod\n",
			[]appDB{{name: "prod", host: "localhost", known: true}},
		},
		{"only .env.local", "", "export DATABASE_URL=mysql://a:b@localhost/x\n", []appDB{{name: "x", host: "localhost", known: true}}},
		{"PostgreSQL", "DATABASE_URL=postgresql://a:b@localhost/x\n", "", nil},
		{"interpolated", "DATABASE_URL=mysql://a:b@localhost/${DB_NAME}\n", "", []appDB{{}}},
		{"no database", "APP_ENV=prod\n", "", nil},
		{"Laravel interpolated", "", "DB_DATABASE=0$", []appDB{{}}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			if got := envDB(c.env, c.local); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// FuzzAppConfig feeds arbitrary configuration files to the readers: they
// must never panic, and every name they report is a literal.
func FuzzAppConfig(f *testing.F) {
	f.Add(typo3Settings, `<?php $GLOBALS['TYPO3_CONF_VARS']['DB']['Connections']['Default']['dbname'] = 'x';`)
	f.Add(`<?php define('DB_NAME', 'wp'); define('DB_HOST', 'localhost');`, "")
	f.Add("DATABASE_URL=mysql://a:b@localhost/x\n", "DB_DATABASE=y\n")
	f.Add(`<?php return array('DB' => array('Connections' => array('Default' => array('dbname' => "a\"b"))));`, `<?php $GLOBALS['TYPO3_CONF_VARS'] = array_replace_recursive($GLOBALS['TYPO3_CONF_VARS'], [`)

	f.Fuzz(func(t *testing.T, a, b string) {
		for _, d := range append(append(wordpressDB(a), typo3DB(a, b)...), envDB(a, b)...) {
			if !d.known && d.name != "" {
				t.Fatalf("unknown database with a name: %+v", d)
			}
		}

		_ = localDB(a, b)
	})
}

func TestLocalDB(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		host, port string
		want       bool
	}{
		{"", "", true},
		{"localhost", "", true},
		{"LOCALHOST", "", true},
		{"127.0.0.1", "", true},
		{"127.0.0.1:3306", "", true},
		{"localhost:/run/mysqld/mysqld.sock", "", true},
		{"p:localhost", "", true},
		{"::1", "", true},
		{"[::1]:3306", "", true},
		{"localhost", "3306", true},
		{"localhost", "3307", false},
		{"127.0.0.1:3307", "", false},
		{"db.example.net", "", false},
		{"10.0.0.5", "", false},
	} {
		if got := localDB(c.host, c.port); got != c.want {
			t.Errorf("localDB(%q, %q) = %v, want %v", c.host, c.port, got, c.want)
		}
	}
}

// fakeSource serves files of one owner; everything else does not exist.
type fakeSource struct {
	source

	uid   int
	files map[string]string
	bad   map[string]error
}

func (f fakeSource) ReadUserFile(abs string, uid int, _ int64) ([]byte, error) {
	if err := f.bad[abs]; err != nil {
		return nil, err
	}

	s, ok := f.files[abs]
	if !ok {
		return nil, fs.ErrNotExist
	}

	if uid != f.uid {
		return nil, errors.New("wrong owner")
	}

	return []byte(s), nil
}

func TestAppDatabases(t *testing.T) {
	t.Parallel()

	src := fakeSource{uid: 1001, files: map[string]string{
		// TYPO3 with Composer: web root public/, configuration one up.
		"/home/t3/htdocs/t3.example/config/system/settings.php":   typo3Settings,
		"/home/t3/htdocs/t3.example/config/system/additional.php": `<?php $GLOBALS['TYPO3_CONF_VARS']['DB']['Connections']['Logs']['host'] = 'db.example.net';`,
		"/home/t3/htdocs/t3.example/.env":                         "DATABASE_URL=mysql://u:p@localhost/typo3_live\n", // same name: listed once
		"/home/wp/htdocs/wp.example/wp-config.php":                `<?php define('DB_NAME', 'wp-shop'); define('DB_HOST', 'localhost');`,
		"/home/env/htdocs/env.example/wp-config.php":              `<?php define('DB_NAME', getenv('X'));`,
		"/home/bad/htdocs/bad.example/wp-config.php":              `<?php define('DB_NAME', 'mysql');`,
	}, bad: map[string]error{
		"/home/env/htdocs/env.example/.env": errors.New("permission denied"),
	}}

	s := &scanner{r: src, users: map[string]passwdEntry{
		"t3": {UID: 1001}, "wp": {UID: 1001}, "env": {UID: 1001}, "bad": {UID: 1001}, "other": {UID: 1002},
	}}

	cases := []struct {
		site      Site
		want      []AppDatabase
		wantCodes map[string]int
	}{
		{Site{User: "t3", Type: "php", DocRoot: "/home/t3/htdocs/t3.example/public"}, []AppDatabase{
			{Name: "typo3_live", App: "typo3", Source: "/home/t3/htdocs/t3.example/config/system/settings.php"},
		}, map[string]int{"app_db_remote": 1}},
		{Site{User: "wp", Type: "wordpress", DocRoot: "/home/wp/htdocs/wp.example"}, []AppDatabase{
			{Name: "wp-shop", App: "wordpress", Source: "/home/wp/htdocs/wp.example/wp-config.php"},
		}, map[string]int{}},
		{Site{User: "env", Type: "wordpress", DocRoot: "/home/env/htdocs/env.example"}, nil, map[string]int{"app_db_unknown": 1, "app_db_unreadable": 1}},
		{Site{User: "bad", Type: "wordpress", DocRoot: "/home/bad/htdocs/bad.example"}, nil, map[string]int{"app_db_name": 1}},
		{Site{User: "wp", Type: "proxy", DocRoot: "/home/wp/htdocs/wp.example"}, nil, map[string]int{}},
		{Site{User: "other", Type: "static", DocRoot: "/home/other/htdocs/o.example"}, nil, map[string]int{}},
	}

	for _, c := range cases {
		site := c.site
		s.appDatabases(&site)

		if !reflect.DeepEqual(site.Databases, c.want) {
			t.Errorf("%s: databases %+v, want %+v", site.User, site.Databases, c.want)
		}

		if got := codes(site.Findings); !reflect.DeepEqual(got, c.wantCodes) {
			t.Errorf("%s: findings %v, want %v", site.User, got, c.wantCodes)
		}
	}
}
