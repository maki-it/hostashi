<?php
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Hostashi's front for Adminer (ADR-0038), installed next to the pinned
// adminer.php under /usr/share/hostashi/adminer. It is the only way in:
//
// - A session starts only with a one-time ticket that the Hostashi agent
//   wrote for one database. The ticket is read and removed on first use; the
//   password in it never reaches the browser (Adminer keeps it in the PHP
//   session, encrypted with a key in a cookie).
// - Adminer's own login form is gone, and its login accepts only the
//   ticket's temporary user, for the ticket's database, on the local
//   MariaDB socket or on the external server the ticket names.
// - Adminer is the build with all its drivers; only two may run: MySQL's
//   ("server") and, for an external PostgreSQL server (ADR-0051), "pgsql".
//   The session's driver is the ticket's; every other driver's parameter
//   is removed before Adminer reads the request.
// - The session ends at the ticket's expiry; the agent drops the user then.
//   The panel can extend or end it (ADR-0038 addendum 1): the agent then
//   writes the new end into SESSION_DIR, read on every request.

namespace Hostashi {

const TICKET_DIR = '/run/hostashi-adminer/tickets';
const SESSION_DIR = '/run/hostashi-adminer/sessions';
const SCHEME_COOKIE = 'hostashi_adminer_scheme';

// The drivers the tool runs, and the parameter of every driver in
// adminer.php (Adminer picks its driver by which one the address has).
const DRIVERS = ['server', 'pgsql'];
const ALL_DRIVERS = ['server', 'pgsql', 'sqlite', 'mssql', 'oracle', 'elastic', 'mongo', 'clickhouse', 'firebird', 'simpledb', 'imap', 'igdb', 'redis', 'dynamodb'];

/** Sends a short page without Adminer and stops. */
function stop(int $status, string $message): never
{
    http_response_code($status);
    header('Content-Type: text/html; charset=utf-8');
    header('Cache-Control: no-store');
    header("Content-Security-Policy: default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'");
    echo "<!DOCTYPE html>\n<html lang=\"en\"><meta charset=\"utf-8\"><meta name=\"robots\" content=\"noindex\">",
        "<title>Database tool</title><p>", htmlspecialchars($message, ENT_QUOTES), "</p></html>\n";
    exit;
}

/** Reads and removes a ticket; null if it is unknown, used or expired. */
function take_ticket(string $id): ?array
{
    if (!preg_match('/^[0-9a-f]{32}$/D', $id)) {
        return null;
    }

    $path = TICKET_DIR . '/' . $id;
    if (is_link($path)) {
        return null;
    }

    $raw = @file_get_contents($path, false, null, 0, 4096);
    // Only the request that removes the file may use it.
    if ($raw === false || !@unlink($path)) {
        return null;
    }

    $t = json_decode($raw, true);
    if (!is_array($t)) {
        return null;
    }

    foreach (['database', 'user', 'password', 'expires', 'ticketExpires'] as $k) {
        if (!isset($t[$k]) || !is_string($t[$k])) {
            return null;
        }
    }

    $expires = strtotime($t['expires']);
    $ticketExpires = strtotime($t['ticketExpires']);
    if ($expires === false || $ticketExpires === false || $ticketExpires < time() || $expires < time()) {
        return null;
    }

    if (!preg_match('/^hostashi_tool_[0-9a-f]{16}$/D', $t['user']) || !preg_match('/^[a-z][a-z0-9_]{0,63}$/D', $t['database'])) {
        return null;
    }

    // MySQL's driver unless the ticket names PostgreSQL's, which needs an
    // external server.
    $driver = $t['driver'] ?? 'server';
    if (!is_string($driver) || !in_array($driver, DRIVERS, true) || ($driver === 'pgsql' && !isset($t['host']))) {
        return null;
    }

    $login = ['database' => $t['database'], 'user' => $t['user'], 'password' => $t['password'], 'expires' => $expires, 'server' => '', 'tls' => '', 'ca' => '', 'driver' => $driver];

    $login['brand'] = ticket_brand($t['brand'] ?? null);

    // An external server (ADR-0041 addendum 1): the agent took host and
    // port from the panel's server list, the pool reaches only its
    // addresses.
    if (isset($t['host'])) {
        $server = remote_server($t);
        if ($server === null) {
            return null;
        }

        $login = array_merge($login, $server);
    }

    return $login;
}

/**
 * The operator's brand (ADR-0104): name, colours and the logo's version,
 * each empty when it is Hostashi's own or malformed. The colours and the
 * version go into the page's styles, so nothing but hex digits passes.
 */
function ticket_brand(mixed $b): array
{
    $brand = ['name' => '', 'colors' => [], 'logo' => ''];
    if (!is_array($b)) {
        return $brand;
    }

    $name = $b['name'] ?? '';
    if (is_string($name) && preg_match('/^[^\p{Cc}\p{Cf}\p{Co}\p{Zl}\p{Zp}<>"]{1,40}$/Du', $name)) {
        $brand['name'] = $name;
    }

    $logo = $b['logo'] ?? '';
    if (is_string($logo) && preg_match('/^[0-9a-f]{16}$/D', $logo)) {
        $brand['logo'] = $logo;
    }

    $colors = [];
    foreach (['brand', 'onBrand', 'light', 'dark'] as $k) {
        $c = is_array($b['colors'] ?? null) ? ($b['colors'][$k] ?? '') : '';
        if (is_string($c) && preg_match('/^#[0-9a-f]{6}$/D', $c)) {
            $colors[$k] = $c;
        }
    }
    if (count($colors) === 4) {
        $brand['colors'] = $colors;
    }

    return $brand;
}

/** "the Hostashi panel", with the operator's own name if there is one. */
function panel_name(array $login): string
{
    return 'the ' . ($login['brand']['name'] !== '' ? $login['brand']['name'] : 'Hostashi') . ' panel';
}

/** The server, TLS mode and CA of an external ticket; null if malformed. */
function remote_server(array $t): ?array
{
    $host = $t['host'] ?? null;
    $port = $t['port'] ?? null;
    $tls = $t['tls'] ?? null;
    $ca = $t['caFile'] ?? '';

    if (!is_string($host) || !is_int($port) || $port < 1 || $port > 65535 || !in_array($tls, ['verify', 'verify-ca', 'none'], true) || !is_string($ca)) {
        return null;
    }

    $ip = filter_var($host, FILTER_VALIDATE_IP);
    if ($ip === false && !preg_match('/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$/D', $host)) {
        return null;
    }

    if ($tls === 'verify-ca' ? !preg_match('~^/etc/hostashi-adminer/servers/ca-[0-9]+\.pem$~D', $ca) : $ca !== '') {
        return null;
    }

    $name = str_contains($host, ':') ? '[' . $host . ']' : $host;

    return ['server' => $name . ':' . $port, 'tls' => $tls, 'ca' => $ca];
}

/** The session's login, null outside a ticket session. */
function session_login(): ?array
{
    $s = $_SESSION['hostashi'] ?? null;
    if (!is_array($s)) {
        return null;
    }

    $s['expires'] = session_end($s['user'] ?? '', $s['expires'] ?? 0);

    // Sessions from before the look (ADR-0038) have no scheme and panel,
    // from before PostgreSQL no driver: they are MySQL's. From before the
    // brand (ADR-0104) they look like Hostashi.
    $s += ['scheme' => '', 'panel' => '', 'driver' => 'server', 'brand' => ticket_brand(null)];
    if (!in_array($s['driver'], DRIVERS, true)) {
        return null;
    }

    // The scheme chosen with the button in the tool's top bar.
    $scheme = $_COOKIE[SCHEME_COOKIE] ?? null;
    if (is_string($scheme) && in_array($scheme, ['light', 'dark', 'system'], true)) {
        $s['scheme'] = $scheme === 'system' ? '' : $scheme;
    }

    return $s;
}

/**
 * The end of user's session as the agent last wrote it: later after the
 * panel extended it, 0 after the panel ended it. Without a file (a session
 * from before the file existed) the ticket's end stays.
 */
function session_end(mixed $user, mixed $expires): int
{
    $expires = is_int($expires) ? $expires : 0;
    if (!is_string($user) || !preg_match('/^hostashi_tool_[0-9a-f]{16}$/D', $user)) {
        return 0;
    }

    $path = SESSION_DIR . '/' . $user;
    if (is_link($path)) {
        return 0;
    }

    $raw = @file_get_contents($path, false, null, 0, 32);
    if ($raw === false) {
        return $expires;
    }

    return preg_match('/^(0|[1-9][0-9]{0,11})$/D', $raw) ? (int) $raw : 0;
}

/**
 * The panel's page that ends or extends this session with one click
 * (action "end" or "extend"); the panel asks before it acts.
 */
function panel_session_link(array $login, string $action): string
{
    return $login['panel'] . '/#/databases?db=' . rawurlencode($login['database'])
        . '&tool=' . $action . '&session=' . rawurlencode($login['user']);
}

/**
 * The look the panel asks for along with the ticket: the user's colour
 * scheme and the panel's port. Both only change how the page looks; the
 * panel's address is this server's own name, never taken from the request.
 */
function panel_look(): array
{
    $scheme = $_GET['scheme'] ?? '';
    $port = $_GET['panel'] ?? '';
    $host = $_SERVER['SERVER_NAME'] ?? '';
    $panel = '';

    if (is_string($port) && preg_match('/^[1-9][0-9]{0,4}$/D', $port) && (int) $port <= 65535
        && is_string($host) && preg_match('/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$/D', $host)) {
        $panel = 'https://' . $host . ((int) $port === 443 ? '' : ':' . (int) $port);
    }

    return ['scheme' => in_array($scheme, ['light', 'dark'], true) ? $scheme : '', 'panel' => $panel];
}

// Requests may only reach Adminer through this file.
if (basename($_SERVER['SCRIPT_FILENAME'] ?? '') !== 'index.php') {
    stop(404, 'Not found.');
}

// Adminer starts the session itself; the wrapper needs it first, with the
// same settings (the pool sets cookie_secure, httponly and samesite).
session_cache_limiter('');
session_name('hostashi_adminer');
session_start();

// Nobody logs in through Adminer's form or with a login of their own, and
// no driver runs but the session's (set again below). An address with
// another driver or extension is sent to the session's own: Adminer
// builds its links from the address, not from $_GET.
unset($_POST['auth']);
$drivers = [];
foreach (ALL_DRIVERS as $d) {
    if (isset($_GET[$d])) {
        $drivers[$d] = $_GET[$d];
    }
    unset($_GET[$d]);
}
$ext = isset($_GET['ext']);
unset($_GET['ext']);

$ticket = $_GET['ticket'] ?? null;
$ticketLogin = false;

if (is_string($ticket)) {
    $t = take_ticket($ticket);
    if ($t === null) {
        stop(403, 'This link is used up or expired. Open the database again from the panel.');
    }

    // A ticket replaces whatever session this browser had.
    $_SESSION = [];
    session_regenerate_id(true);
    // Adminer's CSRF token, made as Adminer makes it. Without one, Adminer
    // reports any failed connection after the ticket (a wrong CA, a server
    // that is down) as "Session expired" instead of the server's error.
    $_SESSION['token'] = bin2hex(random_bytes(16));
    $_SESSION['hostashi'] = [
        'database' => $t['database'], 'user' => $t['user'], 'expires' => $t['expires'],
        'server' => $t['server'], 'tls' => $t['tls'], 'ca' => $t['ca'], 'driver' => $t['driver'], 'brand' => $t['brand'],
    ] + panel_look();

    $_POST['auth'] = [
        'driver' => $t['driver'], 'server' => '', 'username' => $t['user'],
        'password' => $t['password'], 'db' => $t['database'], 'permanent' => '',
    ];
    $ticketLogin = true;

    // Opened from the panel, the tool looks like the panel again.
    setcookie(SCHEME_COOKIE, '', ['expires' => 1, 'path' => '/', 'secure' => true, 'samesite' => 'Strict']);
    unset($_COOKIE[SCHEME_COOKIE]);

    // The ticket leaves the address; Adminer redirects to its own.
    unset($_GET['ticket'], $_GET['scheme'], $_GET['panel']);
    $_SERVER['REQUEST_URI'] = '/';
    $_SERVER['REQUEST_METHOD'] = 'POST';
}

$login = session_login();

if ($login === null) {
    stop(403, 'Open a database from the panel to use this tool.');
}

if ($login['expires'] < time()) {
    $_SESSION = [];
    session_destroy();
    stop(403, 'The session has ended. Open the database again from ' . panel_name($login) . '.');
}

// Adminer's logout only forgets this browser's login: the temporary user
// and its connections would live on. Only the panel can end the session
// (ADR-0038 addendum 1), so the logout goes there and asks to end it.
if (isset($_POST['logout']) && !$ticketLogin) {
    $_SESSION = [];
    session_destroy();
    if ($login['panel'] === '') {
        stop(200, 'Logged out of this browser. End the session under Databases in ' . panel_name($login) . '; it also ends by itself at its time.');
    }

    header('Location: ' . panel_session_link($login, 'end'), true, 303);
    exit;
}

// Adminer's own styles, scripts and images (?file=...) need no login; any
// other request names the ticket's user and database.
$static = array_diff(array_keys($_GET), ['file', 'version']) === [] && is_string($_GET['file'] ?? null);

// Only the ticket's user and database, with the session's driver. Its
// server is always the ticket's (Tool::credentials), so the address
// carries it empty; MySQL's driver is Adminer's default and needs none.
$own = $login['driver'] === 'server' ? [] : [$login['driver'] => ''];
if (!$ticketLogin && !$static && ($ext || $drivers !== $own || ($_GET['username'] ?? null) !== $login['user'] || ($_GET['db'] ?? '') !== $login['database'])) {
    header('Location: /?' . ($login['driver'] === 'server' ? '' : $login['driver'] . '=&') . 'username=' . rawurlencode($login['user'])
        . '&db=' . rawurlencode($login['database']), true, 303);
    exit;
}

if (!$ticketLogin && !$static && $login['driver'] !== 'server') {
    $_GET[$login['driver']] = '';
}

define('Hostashi\TICKET_LOGIN', $ticketLogin);
define('Hostashi\LOGIN', $login);
}

namespace {
    // Adminer asks for this object while adminer.php loads; its class
    // extends Adminer's own and so is declared only then.
    function adminer_object()
    {
        require __DIR__ . '/tool.php';

        return new \Hostashi\Tool();
    }

    require __DIR__ . '/adminer.php';
}
