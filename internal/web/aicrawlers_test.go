// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// fetchUA fetches a path of the test nginx with a User-Agent.
func (e *env) fetchUA(t *testing.T, host, p, ua string) int {
	t.Helper()

	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(e.port), 2*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	_, _ = fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: %s\r\nConnection: close\r\n\r\n", p, host, ua)

	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		return 0
	}

	defer resp.Body.Close()

	_, _ = io.Copy(io.Discard, resp.Body)

	return resp.StatusCode
}

const (
	gptBot  = "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; GPTBot/1.4; +https://openai.com/gptbot)"
	browser = "Mozilla/5.0 (X11; Linux x86_64) Firefox/140.0"
)

func TestAICrawlerRe(t *testing.T) {
	re := regexp.MustCompile("(?i)" + aiCrawlerRe)

	for ua, want := range map[string]bool{
		gptBot: true,
		"Mozilla/5.0 (compatible; ClaudeBot/1.0; +claudebot@anthropic.com)":                         true,
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; PerplexityBot/1.0)":         true,
		"meta-externalagent/1.1 (+https://developers.facebook.com/docs/sharing/webmasters/crawler)": true,
		"CCBot/2.0 (https://commoncrawl.org/faq/)":                                                  true,
		"gptbot": true,
		browser:  false,
		"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)": false,
		"Mozilla/5.0 (compatible; bingbot/2.0)":                                    false,
		"NotGPTBot/1.0":                                                            false,
		"GPTBotX":                                                                  false,
		"Mozilla/5.0 Claude-Userx":                                                 false,
		"":                                                                         false,
	} {
		if got := re.MatchString(ua); got != want {
			t.Errorf("%q: %v, want %v", ua, got, want)
		}
	}

	// nginx turns \t, \r and \n inside quotes into control characters.
	for _, bad := range []string{`\t`, `\r`, `\n`, `"`} {
		if strings.Contains(aiCrawlerRe, bad) {
			t.Errorf("pattern holds %s: %s", bad, aiCrawlerRe)
		}
	}
}

func TestAICrawlersRenderOnlyWhenUsed(t *testing.T) {
	n := &Nginx{
		Ctl: &testCtl{}, Listen: []string{"80"},
		ControlSocket: "/run/x.sock", PIDFile: "/run/x.pid", ErrorLog: "/var/log/x", MimeTypes: "/etc/x",
	}
	s := Site{User: "alpha", Domains: []string{"alpha.example.com"}, Root: "/srv/alpha/htdocs", Home: "/srv/alpha"}

	f, err := n.Render(Desired{Sites: []Site{s}}, 1)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(f.Content["nginx.conf"]), "hostashi_ai_crawler") {
		t.Error("map without a site that uses it")
	}

	s.Hardening.AICrawlers = agentapi.AICrawlersLimit

	f, err = n.Render(Desired{Sites: []Site{s}}, 1)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(f.Content["nginx.conf"]), "map $http_user_agent $hostashi_ai_crawler") {
		t.Error("no map with a site that limits AI crawlers")
	}

	if !strings.Contains(string(f.Content["sites/alpha.conf"]), "limit_req_zone $hostashi_ai_crawler_req zone=hostashi_ai_") {
		t.Errorf("no zone:\n%s", f.Content["sites/alpha.conf"])
	}

	// A disabled site does not need the map.
	s.Disabled = true

	f, err = n.Render(Desired{Sites: []Site{s}}, 1)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(f.Content["nginx.conf"]), "hostashi_ai_crawler") {
		t.Error("map for a disabled site")
	}
}

func TestAICrawlersValidate(t *testing.T) {
	for _, v := range []string{"", "limit", "block"} {
		if err := (agentapi.WebHardening{AICrawlers: v}).Validate(false); err != nil {
			t.Errorf("%q: %v", v, err)
		}
	}

	for _, v := range []string{"Block", "off", "deny", " limit"} {
		if err := (agentapi.WebHardening{AICrawlers: v}).Validate(true); err == nil {
			t.Errorf("%q accepted", v)
		}
	}
}

// TestAICrawlersServed checks both levels with the real nginx: other
// visitors and robots.txt are never touched, crawlers are blocked or
// limited, and the login's own limit_req keeps the crawler limit.
func TestAICrawlersServed(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()

	s := e.site(t, "alpha", "static", "alpha.example.com")
	s.PHPSocket = filepath.Join(e.dir, "php.sock")
	s.Hardening = agentapi.WebHardening{LimitFiles: []string{"wp-login.php"}, AICrawlers: agentapi.AICrawlersBlock}
	fcgiServer(t, s.PHPSocket)

	for name, body := range map[string]string{"index.php": "<?php", "wp-login.php": "<?php", "robots.txt": "User-agent: *"} {
		if err := os.WriteFile(filepath.Join(s.Root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := e.r.Recover(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := e.r.Apply(ctx, Desired{Sites: []Site{s}}); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		path, ua string
		want     int
	}{
		{"/", browser, http.StatusOK},
		{"/?q=1", browser, http.StatusOK},
		{"/", gptBot, http.StatusForbidden},
		{"/immobilien/?ort=x", gptBot, http.StatusForbidden},
		{"/wp-login.php", gptBot, http.StatusForbidden},
		{"/robots.txt", gptBot, http.StatusOK},
		{"/robots.txt", browser, http.StatusOK},
	} {
		if got := e.fetchUA(t, "alpha.example.com", c.path, c.ua); got != c.want {
			t.Errorf("block %s %q: %d, want %d", c.path, c.ua, got, c.want)
		}
	}

	s.Hardening.AICrawlers = agentapi.AICrawlersLimit
	if _, err := e.r.Apply(ctx, Desired{Sites: []Site{s}}); err != nil {
		t.Fatal(err)
	}

	// Other visitors are never counted.
	for range agentapi.AICrawlerBurst + 5 {
		if got := e.fetchUA(t, "alpha.example.com", "/?q=1", browser); got != http.StatusOK {
			t.Fatalf("browser: %d", got)
		}
	}

	// Crawlers share one bucket: the burst passes, then 429, also on the
	// login, which has its own limit_req.
	limited := 0

	for range agentapi.AICrawlerBurst + 3 {
		if got := e.fetchUA(t, "alpha.example.com", "/?q=1", gptBot); got == http.StatusTooManyRequests {
			limited++
		}
	}

	if limited == 0 {
		t.Fatal("AI crawler was never limited")
	}

	if got := e.fetchUA(t, "alpha.example.com", "/wp-login.php", gptBot); got != http.StatusTooManyRequests {
		t.Errorf("login after the burst: %d, want 429", got)
	}

	if got := e.fetchUA(t, "alpha.example.com", "/robots.txt", gptBot); got != http.StatusOK {
		t.Errorf("robots.txt after the burst: %d, want 200", got)
	}

	if got := e.fetchUA(t, "alpha.example.com", "/", browser); got != http.StatusOK {
		t.Errorf("browser after the burst: %d, want 200", got)
	}
}
