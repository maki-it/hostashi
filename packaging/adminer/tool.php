<?php
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Adminer as Hostashi runs it (ADR-0038), through Adminer's extension
// interface: one login (the ticket's temporary user), one server (the local
// MariaDB socket or the ticket's external server), one driver (MySQL's or,
// for PostgreSQL, pgsql), one database, no permanent login and nothing
// loaded from adminer.org. index.php checks the ticket and the session before this
// class is used. adminer.css gives it the panel's look; the script in
// head() rebuilds the top bar like the panel's and makes the sidebar's
// width adjustable.

namespace Hostashi;

class Tool extends \Adminer\Adminer
{
    public function name()
    {
        return "<a href='?username=" . rawurlencode(LOGIN['user']) . '&amp;db=' . rawurlencode(LOGIN['database'])
            . "' id='h1'>Database " . \Adminer\h(LOGIN['database']) . '</a>';
    }

    // Hostashi's look, in the colour scheme the user has in the panel:
    // "light", "dark" or "" for the system's. The pool runs with chdir=/,
    // so the file is named here instead of found next to the script.
    public function css()
    {
        $v = @filemtime(__DIR__ . '/adminer.css');

        return ['adminer.css?v=' . ($v === false ? 0 : $v) => LOGIN['scheme']];
    }

    // The scheme on <html> for adminer.css, and the top bar in the panel's
    // words: "Hosting › Databases › <db> › …" instead of driver and server,
    // with the session's end, the way back and the logout in one row. The
    // sidebar gets the width this browser last gave it before it is drawn.
    // Before that, the operator's brand. Returning false leaves out
    // Adminer's own icon.
    public function head($dark = null)
    {
        $scheme = json_encode(LOGIN['scheme'], JSON_HEX_TAG | JSON_HEX_AMP);
        $panel = json_encode(LOGIN['panel'] === '' ? '' : LOGIN['panel'] . '/#/databases', JSON_HEX_TAG | JSON_HEX_AMP);
        $db = json_encode(LOGIN['database'], JSON_HEX_TAG | JSON_HEX_AMP);
        $cookie = json_encode(SCHEME_COOKIE);
        echo \Adminer\script(<<<JS
            if ($scheme) document.documentElement.dataset.scheme = $scheme;
            const hostashiSide = hostashiSidebar();
            document.addEventListener('DOMContentLoaded', () => {
                hostashiSide();
                hostashiTables();
                const b = document.getElementById('breadcrumb');
                hostashiSchemeButton($cookie);
                if (b) hostashiCrumbs(b, $panel, $db);
                const end = document.getElementById('hostashi-ends');
                if (!end) return;
                const tick = () => {
                    const m = Math.max(0, Math.ceil((end.dataset.expires * 1000 - Date.now()) / 60000));
                    end.replaceChildren();
                    if (m > 0) {
                        const w = document.createElement('span');
                        w.className = 'ends-word';
                        w.textContent = 'Session ends in ';
                        end.append(w, m + ' min');
                    } else {
                        end.textContent = 'Session ended';
                    }
                    end.classList.toggle('soon', m <= 5);
                };
                tick();
                setInterval(tick, 20000);

                // After "+30 min" the panel moved the end: read it again
                // from this database's start page when the tab is back.
                const extend = document.getElementById('hostashi-extend');
                const home = document.getElementById('h1');
                let asked = false;
                if (extend) extend.addEventListener('click', () => { asked = true; });
                const refresh = async () => {
                    if (!asked || document.visibilityState !== 'visible' || !home) return;
                    asked = false;
                    try {
                        const r = await fetch(home.href, { credentials: 'same-origin', redirect: 'error' });
                        if (!r.ok) return;
                        const doc = new DOMParser().parseFromString(await r.text(), 'text/html');
                        const at = doc.getElementById('hostashi-ends')?.dataset.expires;
                        if (at && /^[0-9]+$/.test(at)) {
                            end.dataset.expires = at;
                            tick();
                        }
                    } catch {
                        // The next page load shows the end anyway.
                    }
                };
                addEventListener('focus', refresh);
                document.addEventListener('visibilitychange', refresh);
            });

            // The panel's colour scheme button: light, dark, system in turn.
            // It changes the page in place, so a typed query stays, and a
            // cookie tells the next page. The panel's own setting stays.
            function hostashiSchemeButton(cookie) {
                const bar = document.getElementById('hostashi-bar');
                if (!bar) return;
                const root = document.documentElement;
                const names = { light: 'Light', dark: 'Dark', system: 'System' };
                const order = Object.keys(names);
                const current = () => root.dataset.scheme || 'system';
                const next = () => order[(order.indexOf(current()) + 1) % order.length];

                const b = document.createElement('button');
                b.type = 'button';
                b.id = 'hostashi-scheme';
                const label = () => {
                    b.title = 'Colour scheme: ' + names[current()] + ' (next: ' + names[next()] + ')';
                    b.setAttribute('aria-label', b.title);
                };
                b.addEventListener('click', () => {
                    const s = next();
                    if (s === 'system') delete root.dataset.scheme; else root.dataset.scheme = s;
                    document.cookie = cookie + '=' + s + '; path=/; secure; samesite=strict';

                    // Adminer's dark styles belong between its own and
                    // adminer.css; it leaves them out of a light page.
                    let dark = document.querySelector('link[href*="dark.css"]');
                    if (!dark) {
                        const base = document.querySelector('link[href*="default.css"]');
                        dark = base.cloneNode();
                        dark.setAttribute('href', base.getAttribute('href').replace('default.css', 'dark.css'));
                        base.after(dark);
                    }
                    dark.media = s === 'dark' ? 'all' : s === 'light' ? 'not all' : '(prefers-color-scheme: dark)';
                    const meta = document.querySelector('meta[name="color-scheme"]');
                    if (meta) meta.content = s === 'system' ? 'light dark' : s;
                    label();
                });
                label();
                bar.insertBefore(b, document.getElementById('hostashi-panel'));
            }

            // The sidebar's width: applied now from this browser's storage, and
            // with a handle on its edge once the returned function runs. Drag
            // it or use the arrow keys; a double click or Home resets it.
            // adminer.css keeps the sidebar within half the window.
            function hostashiSidebar() {
                const key = 'hostashi.sidebar', min = 200, limit = 800, step = 16;
                const root = document.documentElement;
                const clamp = (w) => Math.round(Math.min(limit, Math.max(min, w)));
                const apply = (w) => root.style.setProperty('--side-user', w + 'px');
                try {
                    const saved = localStorage.getItem(key);
                    if (saved !== null && /^[0-9]{1,4}$/.test(saved)) apply(clamp(Number(saved)));
                } catch {
                    // Without storage the width lasts for this page.
                }

                return () => {
                    const menu = document.getElementById('menu');
                    if (!menu) return;
                    const h = document.createElement('div');
                    h.id = 'hostashi-resize';
                    h.tabIndex = 0;
                    h.title = 'Drag to resize, double-click to reset';
                    h.setAttribute('role', 'separator');
                    h.setAttribute('aria-orientation', 'vertical');
                    h.setAttribute('aria-label', 'Sidebar width');
                    h.setAttribute('aria-controls', 'menu');
                    h.setAttribute('aria-valuemin', min);

                    const width = () => Math.round(menu.getBoundingClientRect().width);
                    const max = () => Math.max(min, Math.min(limit, Math.floor(innerWidth / 2)));
                    const report = () => {
                        h.setAttribute('aria-valuemax', max());
                        h.setAttribute('aria-valuenow', width());
                    };
                    const set = (w) => { apply(clamp(Math.min(max(), w))); report(); };
                    const save = () => {
                        try { localStorage.setItem(key, width()); } catch { /* see above */ }
                    };
                    const reset = () => {
                        root.style.removeProperty('--side-user');
                        try { localStorage.removeItem(key); } catch { /* see above */ }
                        report();
                    };

                    let grab = null;
                    let moved = false;
                    h.addEventListener('pointerdown', (e) => {
                        if (e.button !== 0) return;
                        e.preventDefault();
                        h.focus({ preventScroll: true });
                        h.setPointerCapture(e.pointerId);
                        grab = e.clientX - width();
                        moved = false;
                        root.classList.add('hostashi-resizing');
                    });
                    h.addEventListener('pointermove', (e) => {
                        if (grab === null) return;
                        moved = true;
                        set(e.clientX - grab);
                    });
                    h.addEventListener('lostpointercapture', () => {
                        grab = null;
                        root.classList.remove('hostashi-resizing');
                        if (moved) save();
                    });
                    h.addEventListener('dblclick', reset);
                    h.addEventListener('keydown', (e) => {
                        if (e.ctrlKey || e.altKey || e.metaKey) return;
                        if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
                            set(width() + (e.key === 'ArrowRight' ? step : -step));
                            save();
                        } else if (e.key === 'Home') {
                            reset();
                        } else {
                            return;
                        }
                        e.preventDefault();
                    });
                    addEventListener('resize', report);
                    menu.after(h);
                    report();
                };
            }

            // The table list stays where it was on the page before, with the
            // open table in view, and its tooltips carry the full name.
            function hostashiTables() {
                const menu = document.getElementById('menu');
                const list = document.getElementById('tables');
                if (!menu || !list) return;
                for (const li of list.children) {
                    const name = li.querySelector('.structure')?.textContent;
                    if (!name) continue;
                    for (const a of li.querySelectorAll('[title]')) a.title = name + '\\n' + a.title;
                }

                const key = 'hostashi.tables';
                try {
                    menu.scrollTop = Number(sessionStorage.getItem(key)) || 0;
                } catch {
                    // Without storage only the open table is brought into view.
                }
                const open = list.querySelector('.active')?.closest('li');
                if (open) {
                    const m = menu.getBoundingClientRect(), o = open.getBoundingClientRect();
                    if (o.top < m.top || o.bottom > m.bottom) menu.scrollTop += o.top - m.top - (m.height - o.height) / 2;
                }
                addEventListener('pagehide', () => {
                    try { sessionStorage.setItem(key, Math.round(menu.scrollTop)); } catch { /* see above */ }
                });
            }

            // Adminer's breadcrumb is "driver » server » db » … » page", as
            // links and text. Driver and server go; the panel's levels lead.
            function hostashiCrumbs(b, panel, db) {
                const crumbs = [{ label: 'Hosting' }, { label: 'Databases', href: panel || undefined }];
                let skip = 2;
                for (const n of [...b.childNodes]) {
                    if (n.nodeType === 1 && n.tagName === 'A') {
                        if (skip-- > 0) continue;
                        crumbs.push({ label: n.textContent, href: n.getAttribute('href') });
                    } else if (n.nodeType === 3) {
                        for (const part of n.textContent.split('»')) {
                            const t = part.trim();
                            if (t !== '') crumbs.push({ label: t === 'Database: ' + db ? db : t });
                        }
                    }
                }
                if (crumbs.length === 2) crumbs.push({ label: db });
                for (const n of [...b.childNodes]) {
                    if (n.nodeType === 3 || (n.nodeType === 1 && n.tagName === 'A')) n.remove();
                }

                const ol = document.createElement('ol');
                ol.className = 'crumbs';
                crumbs.forEach((c, i) => {
                    const last = i === crumbs.length - 1;
                    const li = document.createElement('li');
                    const e = document.createElement(c.href && !last ? 'a' : 'span');
                    e.textContent = c.label;
                    e.title = c.label;
                    if (c.href && !last) e.href = c.href;
                    if (last) e.setAttribute('aria-current', 'page');
                    li.append(e);
                    if (!last) {
                        const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
                        const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
                        svg.setAttribute('viewBox', '0 0 256 256');
                        svg.setAttribute('aria-hidden', 'true');
                        path.setAttribute('d', 'M96 48l80 80-80 80');
                        path.setAttribute('fill', 'none');
                        path.setAttribute('stroke', 'currentColor');
                        path.setAttribute('stroke-width', '16');
                        path.setAttribute('stroke-linecap', 'round');
                        path.setAttribute('stroke-linejoin', 'round');
                        svg.append(path);
                        li.append(svg);
                    }
                    ol.append(li);
                });
                b.prepend(ol);

                const bar = document.getElementById('hostashi-bar');
                const logout = document.querySelector('.logout');
                if (bar) b.append(bar);
                if (logout) b.append(logout.closest('form'));
                b.classList.add('hostashi');

                // Only when short of room: "Hosting" goes first, "Databases"
                // turns into "…", then adminer.css shortens the database's
                // name (.tight) and last the names after it.
                const items = [...ol.children];
                const cut = () => ol.scrollWidth > ol.clientWidth + 1 || items.some((li) => li.firstChild.scrollWidth > li.firstChild.clientWidth + 1);
                const fit = () => {
                    items[0].hidden = false;
                    items[1].firstChild.textContent = 'Databases';
                    items[2].style.minWidth = '';
                    ol.classList.remove('tight');
                    if (cut()) items[0].hidden = true;
                    if (cut()) items[1].firstChild.textContent = '…';
                    if (cut()) {
                        // The database gives way first, down to 150px.
                        items[2].style.minWidth = Math.min(150, items[2].offsetWidth) + 'px';
                        ol.classList.add('tight');
                    }
                };
                // The bar's width changes with the window and the sidebar.
                fit();
                new ResizeObserver(fit).observe(b);
                document.fonts.ready.then(fit);
            }
            JS);

        return !self::brand();
    }

    // The operator's colours and logo or first letter (ADR-0104) over
    // adminer.css, whichever of the two loads last: ":root:root" outranks
    // its selectors. index.php let only hex digits through. Says whether
    // it wrote the page's icon.
    private static function brand(): bool
    {
        $b = LOGIN['brand'];
        $css = '';
        if ($b['colors'] !== []) {
            $c = $b['colors'];
            $set = fn(string $accent, string $on): string => "{--accent:$accent;--focus:$accent;--primary:$accent;--on-primary:$on;--active-bar:$accent;--brand:{$c['brand']};--on-brand:{$c['onBrand']}}";
            $dark = $set($c['dark'], '#0d1f1a');
            $css = ':root:root' . $set($c['light'], '#ffffff') . ":root:root[data-scheme=\"dark\"]$dark"
                . "@media (prefers-color-scheme:dark){:root:root:not([data-scheme=\"light\"])$dark}";
        }

        $logo = $b['logo'] === '' ? '' : '/brand/logo?v=' . $b['logo'];
        if ($logo !== '') {
            $css .= ":root #menu h1::before{content:\"\";background:url(\"$logo\") center/contain no-repeat}";
        } elseif ($b['name'] !== '') {
            // Escaped by code point, so no letter ends the string.
            $css .= sprintf(':root #menu h1::before{content:"\\%x "}', mb_ord(mb_strtoupper(mb_substr($b['name'], 0, 1, 'UTF-8'), 'UTF-8'), 'UTF-8'));
        }

        if ($css !== '') {
            echo '<style', \Adminer\nonce(), ">$css</style>\n";
        }
        if ($logo !== '') {
            echo "<link rel='icon' href='$logo'>\n";
        }

        return $logo !== '';
    }

    // The session's end and the way back to the panel, moved into the top
    // bar by the script in head().
    public function navigation($missing)
    {
        parent::navigation($missing);
        $left = max(0, (int) ceil((LOGIN['expires'] - time()) / 60));
        echo "<div id='hostashi-bar'><span id='hostashi-ends' data-expires='", (int) LOGIN['expires'], "'>",
            "<span class='ends-word'>Session ends in </span>$left min</span>";
        if (LOGIN['panel'] !== '') {
            // Only the panel extends or ends the session (ADR-0038
            // addendum 1); the tool itself has no way to.
            // The panel extends the session with one click and this page
            // picks up the new end when it gets the focus back.
            $back = \Adminer\h(LOGIN['panel'] . '/#/databases?db=' . rawurlencode(LOGIN['database']));
            $extend = \Adminer\h(panel_session_link(LOGIN, 'extend'));
            echo "<a id='hostashi-extend' href='$extend' target='_blank' rel='noopener' title='Extend this session by 30 minutes in the panel'>+30 min</a>",
                "<a id='hostashi-panel' href='$back'>Back to panel</a>";
        }
        echo "</div>\n";
    }

    // The empty server is mysqli's default: localhost over the socket. An
    // external server comes from the ticket, never from the request. Adminer
    // asks for this before every connection: a driver other than the
    // session's never connects.
    public function credentials()
    {
        if (\Adminer\DRIVER !== LOGIN['driver']) {
            stop(403, 'Open the database from ' . panel_name(LOGIN) . '.');
        }

        return [LOGIN['server'] ?? '', LOGIN['user'], \Adminer\get_password()];
    }

    // TLS to an external server: the system CAs or the server's own CA,
    // always with the certificate and host name checked; nothing for the
    // local socket or a server without TLS.
    public function connectSsl()
    {
        if (LOGIN['driver'] === 'pgsql') {
            return ['mode' => self::pgsqlMode()];
        }

        switch (LOGIN['tls'] ?? '') {
            case 'verify':
                return ['key' => '', 'cert' => '', 'ca' => '/etc/ssl/certs/ca-certificates.crt', 'verify' => true];
            case 'verify-ca':
                return ['key' => '', 'cert' => '', 'ca' => LOGIN['ca'], 'verify' => true];
            default:
                return null;
        }
    }

    // Adminer's pgsql driver puts this after "sslmode=" into the libpq
    // connection string, unquoted: the mode, then the CA file to check
    // the certificate against. verify-full checks the host name like
    // MySQL's verify does. The CA paths are fixed or checked by index.php
    // and hold no quote or space. GSSAPI stays off; libpq would try it
    // first otherwise.
    private static function pgsqlMode(): string
    {
        switch (LOGIN['tls'] ?? '') {
            case 'verify':
                return "verify-full sslrootcert='/etc/ssl/certs/ca-certificates.crt' gssencmode=disable";
            case 'verify-ca':
                return "verify-full sslrootcert='" . LOGIN['ca'] . "' gssencmode=disable";
            default:
                return 'disable gssencmode=disable';
        }
    }

    public function login($login, $password)
    {
        if (\Adminer\DRIVER !== LOGIN['driver']) {
            return 'Open the database from ' . \Adminer\h(panel_name(LOGIN)) . '.';
        }

        if ($login !== LOGIN['user'] || !is_string($password) || $password === '') {
            return 'Open the database from ' . \Adminer\h(panel_name(LOGIN)) . '.';
        }

        return true;
    }

    // The ticket's login skips Adminer's form token: it does not come from
    // a form. Every other request with an auth field is removed before
    // Adminer runs (index.php).
    public function verifyLoginToken()
    {
        return !TICKET_LOGIN;
    }

    public function loginForm()
    {
        echo '<p>Open the database from ', \Adminer\h(panel_name(LOGIN)), '.</p>';
    }

    public function permanentLogin($create = false)
    {
        return '';
    }

    public function database()
    {
        return LOGIN['database'];
    }

    public function databases($flush = true)
    {
        return [LOGIN['database']];
    }

    // No version check against adminer.org.
    public function verifyVersion()
    {
        return false;
    }

    // Adminer's policy without adminer.org, and never in a frame.
    public function csp(array $csp)
    {
        foreach ($csp as &$c) {
            $c['connect-src'] = "'self'";
            unset($c['frame-src']);
            $c['frame-ancestors'] = "'none'";
        }

        return $csp;
    }

    public function headers()
    {
        header('Referrer-Policy: no-referrer');
    }

    // Reading SQL files from the server's disk is off.
    public function importServerPath()
    {
        return '';
    }
}
