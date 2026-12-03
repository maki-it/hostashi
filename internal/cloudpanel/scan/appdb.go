// SPDX-License-Identifier: AGPL-3.0-or-later

package scan

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"path"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/dotenv"
)

// AppDatabase is a database the site's application names in its own
// configuration (wp-config.php, TYPO3 settings.php, .env). Only the name is
// kept: users, hosts and passwords never leave the old server. Only
// databases on the old server's own MariaDB are listed; the import reaches
// nothing else.
type AppDatabase struct {
	Name   string `json:"name"`
	App    string `json:"app"`    // wordpress, typo3, env
	Source string `json:"source"` // the file it was read from
}

// MaxAppDatabases bounds the databases one site lists.
const MaxAppDatabases = 20

// Applications an AppDatabase can come from.
var AppDatabaseApps = []string{"wordpress", "typo3", "env"}

// appDB is one database a configuration file names, before the checks.
type appDB struct {
	name, host, port string
	known            bool // the name is a literal, not computed at run time
}

// appDatabases reads the database names from the application configuration
// below the site's document root and its parent (the project root of
// TYPO3, Laravel or Symfony, whose web root is public/). The files belong to
// the site user: read as data, never a final symlink, owner checked.
func (s *scanner) appDatabases(site *Site) {
	if site.Type == "proxy" || site.DocRoot == "" || site.User == "" {
		return
	}

	pw, ok := s.users[site.User]
	if !ok {
		return
	}

	home := "/home/" + site.User
	dirs := []string{site.DocRoot}

	if parent := path.Dir(site.DocRoot); parent != home && strings.HasPrefix(parent, home+"/") {
		dirs = append(dirs, parent)
	}

	read := func(p string) (string, bool) {
		b, err := s.r.ReadUserFile(p, pw.UID, maxSmall)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ENOTDIR) {
			return "", false
		}

		if err != nil {
			site.Findings = append(site.Findings, Finding{SevInfo, "app_db_unreadable", "cannot read the application configuration: " + err.Error(), p, 0})
			return "", false
		}

		return string(b), true
	}

	seen := map[string]bool{}
	add := func(app, src string, dbs []appDB) {
		for _, d := range dbs {
			switch {
			case !d.known:
				site.Findings = append(site.Findings, Finding{SevInfo, "app_db_unknown", "the database name is computed at run time (for example from the environment); enter it by hand for the import", src, 0})
			case d.name == "":
			case !localDB(d.host, d.port):
				site.Findings = append(site.Findings, Finding{SevInfo, "app_db_remote", fmt.Sprintf("database %s is on another host; the import copies only databases on the old server", d.name), src, 0})
			case agentapi.ValidateForeignDBName(d.name) != nil:
				site.Findings = append(site.Findings, Finding{SevInfo, "app_db_name", "the database name is not one the import can copy; enter it by hand", src, 0})
			case seen[d.name]:
			case len(site.Databases) >= MaxAppDatabases:
			default:
				seen[d.name] = true
				site.Databases = append(site.Databases, AppDatabase{Name: d.name, App: app, Source: src})
			}
		}
	}

	for _, dir := range dirs {
		if src, ok := read(dir + "/wp-config.php"); ok {
			add("wordpress", dir+"/wp-config.php", wordpressDB(src))
		}

		for _, t3 := range []struct{ main, extra string }{
			{"config/system/settings.php", "config/system/additional.php"},       // TYPO3 12+, Composer
			{"typo3conf/system/settings.php", "typo3conf/system/additional.php"}, // TYPO3 12+, classic
			{"typo3conf/LocalConfiguration.php", "typo3conf/AdditionalConfiguration.php"},
		} {
			main, ok := read(dir + "/" + t3.main)
			if !ok {
				continue
			}

			extra, _ := read(dir + "/" + t3.extra)
			add("typo3", dir+"/"+t3.main, typo3DB(main, extra))
		}

		env, ok := read(dir + "/.env")
		local, okLocal := read(dir + "/.env.local")

		if ok || okLocal {
			src := dir + "/.env"
			if !ok {
				src = dir + "/.env.local"
			}

			add("env", src, envDB(env, local))
		}
	}
}

// localDB tells whether host and port point at the old server's own
// MariaDB: no host, localhost or a loopback address, port 3306 or a socket.
func localDB(host, port string) bool {
	host = strings.TrimPrefix(strings.TrimSpace(host), "p:") // mysqli persistent

	if h, rest, ok := strings.Cut(host, ":"); ok && !strings.Contains(rest, ":") && !strings.HasPrefix(host, "[") {
		host = h

		if strings.HasPrefix(rest, "/") {
			rest = "" // a socket path
		}

		if port == "" {
			port = rest
		}
	} else if h, p, err := net.SplitHostPort(host); err == nil {
		host = h

		if port == "" {
			port = p
		}
	}

	host = strings.Trim(host, "[]")

	if port != "" && port != "3306" {
		return false
	}

	if host == "" || strings.EqualFold(host, "localhost") {
		return true
	}

	ip := net.ParseIP(host)

	return ip != nil && ip.IsLoopback()
}

// wordpressDB reads DB_NAME and DB_HOST from wp-config.php. The first
// define of each counts, as in PHP.
func wordpressDB(src string) []appDB {
	t := phpTokens(src)
	vals := map[string]*phpVal{}

	for i := 0; i+3 < len(t); i++ {
		if t[i].kind != tokIdent || !strings.EqualFold(t[i].s, "define") || t[i+1].s != "(" || t[i+2].kind != tokStr || t[i+3].s != "," {
			continue
		}

		key := t[i+2].s
		if key != "DB_NAME" && key != "DB_HOST" {
			continue
		}

		p := &phpParser{t: t, i: i + 4}
		v := p.value(0)

		if _, ok := vals[key]; !ok {
			vals[key] = v
		}
	}

	nv, ok := vals["DB_NAME"]
	if !ok {
		return nil
	}

	name, known := nv.literal()
	host, _ := vals["DB_HOST"].literal()

	return []appDB{{name: name, host: host, known: known}}
}

// typo3DB reads the connections from TYPO3's settings.php (or the older
// LocalConfiguration.php) with the overrides of additional.php on top.
func typo3DB(main, extra string) []appDB {
	conf := typo3Return(phpTokens(main))
	if conf == nil {
		return nil
	}

	typo3Overrides(conf, phpTokens(extra))

	db := conf.get("DB")
	if db == nil {
		return nil
	}

	conns := db.get("Connections")
	if conns == nil {
		// TYPO3 up to 8: one connection right below DB.
		if db.get("database") == nil {
			return nil
		}

		return []appDB{typo3Conn(db, "database", "host", "port")}
	}

	if conns.arr == nil {
		return []appDB{{}}
	}

	var out []appDB

	// Default first: it holds the TYPO3 tables.
	keys := make([]string, 0, len(conns.keys))
	if conns.arr["Default"] != nil {
		keys = append(keys, "Default")
	}

	for _, k := range conns.keys {
		if k != "Default" {
			keys = append(keys, k)
		}
	}

	for _, k := range keys {
		c := conns.get(k)
		if drv, ok := c.get("driver").literal(); ok && drv != "" && !strings.Contains(strings.ToLower(drv), "mysql") {
			continue // PostgreSQL, SQLite, ...
		}

		out = append(out, typo3Conn(c, "dbname", "host", "port"))
	}

	return out
}

func typo3Conn(c *phpVal, name, host, port string) appDB {
	n, known := c.get(name).literal()
	h, _ := c.get(host).literal()
	p, _ := c.get(port).literal()

	// An unknown host or port (from the environment) does not make the
	// database remote: the name decides whether it is known.
	return appDB{name: n, host: h, port: p, known: known}
}

// typo3Return returns the array of "return [ ... ];".
func typo3Return(t []phpTok) *phpVal {
	for i := range t {
		if t[i].kind == tokIdent && strings.EqualFold(t[i].s, "return") {
			p := &phpParser{t: t, i: i + 1}

			v := p.value(0)
			if v.arr == nil {
				return nil
			}

			return v
		}
	}

	return nil
}

// typo3Overrides applies the assignments of additional.php to conf:
// $GLOBALS['TYPO3_CONF_VARS']['DB'][...] = value; and
// $GLOBALS['TYPO3_CONF_VARS'] = array_replace_recursive($GLOBALS['TYPO3_CONF_VARS'], [...]).
// Code it does not understand is skipped; a value it cannot read becomes
// unknown.
func typo3Overrides(conf *phpVal, t []phpTok) {
	for i := 0; i < len(t); i++ {
		if t[i].kind != tokVar || t[i].s != "GLOBALS" {
			continue
		}

		var keys []string

		j := i + 1
		for j+2 < len(t) && t[j].s == "[" && t[j+1].kind == tokStr && t[j+2].s == "]" {
			keys = append(keys, t[j+1].s)
			j += 3
		}

		if len(keys) == 0 || keys[0] != "TYPO3_CONF_VARS" || j >= len(t) || t[j].kind != tokPunct || t[j].s != "=" {
			continue
		}

		keys = keys[1:]
		p := &phpParser{t: t, i: j + 1}

		var v *phpVal

		if len(keys) == 0 {
			// Only array_replace_recursive($GLOBALS['TYPO3_CONF_VARS'], [...], ...).
			v = replaceRecursive(p)
			if v == nil {
				continue
			}

			merge(conf, v)

			i = p.i

			continue
		}

		v = p.value(0)
		i = p.i

		at := conf
		for _, k := range keys[:len(keys)-1] {
			next := at.arr[k]
			if next == nil || next.arr == nil {
				next = newArr()
				at.set(k, next)
			}

			at = next
		}

		at.set(keys[len(keys)-1], merge(at.arr[keys[len(keys)-1]], v))
	}
}

// replaceRecursive reads array_replace_recursive($GLOBALS['TYPO3_CONF_VARS'],
// [...], ...) and returns the merged array literals.
func replaceRecursive(p *phpParser) *phpVal {
	if !p.is(tokIdent, "array_replace_recursive") {
		return nil
	}

	p.i++
	if !p.is(tokPunct, "(") {
		return nil
	}

	p.i++

	out := newArr()

	for first := true; p.i < len(p.t); first = false {
		if first {
			// The first argument is the configuration itself.
			p.skipExpr()
		} else {
			v := p.value(0)
			if v.arr == nil {
				return nil
			}

			merge(out, v)
		}

		switch {
		case p.is(tokPunct, ","):
			p.i++
		case p.is(tokPunct, ")"):
			p.i++
			return out
		default:
			return nil
		}
	}

	return nil
}

// envDB reads the database from a .env file and .env.local on top
// (Symfony): DATABASE_URL (Symfony, Shopware, many Node.js and Python
// apps) or DB_DATABASE with DB_CONNECTION mysql or mariadb (Laravel). A
// value that refers to another variable (${X}) is unknown.
func envDB(env, local string) []appDB {
	get := func(key string) (envVal, bool) {
		v, ok := dotenv.Get([]byte(local), key)
		if !ok {
			v, ok = dotenv.Get([]byte(env), key)
		}

		return envVal{v, !strings.ContainsAny(v, "$`")}, ok
	}

	if u, ok := get("DATABASE_URL"); ok {
		if !u.known {
			return []appDB{{}}
		}

		pu, err := url.Parse(u.s)
		if err != nil {
			return nil
		}

		switch strings.ToLower(pu.Scheme) {
		case "mysql", "mysql2", "mysqli", "pdo-mysql", "pdo_mysql", "mariadb":
		default:
			return nil // PostgreSQL, SQLite, ...
		}

		name := strings.TrimPrefix(pu.Path, "/")
		if name == "" {
			return nil
		}

		if n, err := url.PathUnescape(name); err == nil {
			name = n
		}

		return []appDB{{name: name, host: pu.Hostname(), port: pu.Port(), known: true}}
	}

	db, ok := get("DB_DATABASE")
	if !ok {
		return nil
	}

	if c, ok := get("DB_CONNECTION"); ok && c.known && c.s != "mysql" && c.s != "mariadb" {
		return nil // sqlite, pgsql, ...
	}

	if !db.known {
		return []appDB{{}}
	}

	host, _ := get("DB_HOST")
	port, _ := get("DB_PORT")

	return []appDB{{name: db.s, host: host.s, port: port.s, known: true}}
}

type envVal struct {
	s     string
	known bool
}
