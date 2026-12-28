// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"fmt"
	"sort"
)

// InstanceTable says what moving a whole instance to a new server
// (ADR-0094) does with one table of the panel database.
type InstanceTable struct {
	// Move: the rows are copied to the new server. Otherwise they stay on
	// the old one.
	Move bool
	// Keep: the rows stay on the old server, and the panel that imports
	// keeps its own rows of the table instead of emptying it. For this
	// server's own state of the migration; such a table must not point at
	// rows that the import replaces.
	Keep bool
	// Why is the reason, for reviewers of a new migration.
	Why string
}

// InstanceTables lists every table of the panel database. A new migration
// that adds a table must add it here, or TestInstanceTablesComplete fails:
// each table is a conscious choice between moving and staying.
var InstanceTables = map[string]InstanceTable{
	// Accounts and access.
	"users":               {Move: true, Why: "accounts, password hashes and TOTP keep working"},
	"recovery_codes":      {Move: true, Why: "second factor of a moved account"},
	"passkeys":            {Move: true, Why: "work only under the same panel host name"},
	"webauthn_handles":    {Move: true, Why: "belongs to the passkeys"},
	"api_tokens":          {Move: true, Why: "hashes move so scripts keep working"},
	"api_token_sites":     {Move: true, Why: "site scope of a moved token"},
	"site_grants":         {Move: true, Why: "who may manage which site"},
	"ssh_keys":            {Move: true, Why: "SSH and SFTP keys per site"},
	"notification_prefs":  {Move: true, Why: "per-user email choices"},
	"sessions":            {Why: "users log in again on the new server"},
	"invitations":         {Why: "expire anyway; invite again if needed"},
	"email_confirmations": {Why: "short-lived; confirm again if needed"},

	// Sites and what belongs to them.
	"sites":                   {Move: true, Why: "the sites themselves"},
	"site_domains":            {Move: true, Why: "domains of a site"},
	"site_access":             {Move: true, Why: "basic auth and IP rules"},
	"site_auth_users":         {Move: true, Why: "basic auth users"},
	"site_app_env":            {Move: true, Why: "app environment, sealed values are sealed again"},
	"site_git":                {Move: true, Why: "Git deploy settings, sealed values are sealed again"},
	"site_headers":            {Move: true, Why: "security headers"},
	"site_notes":              {Move: true, Why: "internal and agency notes (ADR-0099)"},
	"site_limits":             {Move: true, Why: "resource limits"},
	"site_mail":               {Move: true, Why: "email switch, sender and limits"},
	"site_mail_dkim":          {Move: true, Why: "DKIM keys stay those of the DNS records, sealed again"},
	"site_mail_domains":       {Move: true, Why: "further sender domains"},
	"site_object_cache":       {Move: true, Why: "object cache setting"},
	"site_page_cache":         {Move: true, Why: "page cache setting"},
	"site_php_settings":       {Move: true, Why: "PHP settings"},
	"site_profiles":           {Move: true, Why: "app profile and overrides"},
	"site_realip":             {Move: true, Why: "real client IP setting"},
	"site_scan":               {Move: true, Why: "virus scan schedule"},
	"site_snippets":           {Move: true, Why: "custom nginx snippets"},
	"site_wordpress_rewrites": {Move: true, Why: "WordPress settings"},
	"databases":               {Move: true, Why: "site databases (contents travel as dumps)"},
	"database_users":          {Move: true, Why: "site database users (hashes travel with the dump step)"},
	"cron_jobs":               {Move: true, Why: "imported paused, started at the close"},

	// Server-wide settings.
	"settings":          {Move: true, Why: "panel settings; keys that name this server are filtered on import"},
	"branding":          {Move: true, Why: "name, logo, color and links of the panel (ADR-0104)"},
	"limit_presets":     {Move: true, Why: "limit presets"},
	"profiles":          {Move: true, Why: "own app profiles"},
	"parked_domains":    {Move: true, Why: "parked domains with owners"},
	"status_pages":      {Move: true, Why: "maintenance and parking pages"},
	"status_page_files": {Move: true, Why: "files of those pages"},
	"dns_accounts":      {Move: true, Why: "DNS-01 accounts, sealed values are sealed again"},
	"db_servers":        {Move: true, Why: "external database servers, sealed values are sealed again"},
	"audit_log":         {Move: true, Why: "kept, plus one entry for the migration"},

	// History and runs of the old machine (Kim, 2026-12-06: stays).
	"host_samples":          {Why: "metrics of the old hardware"},
	"host_live_samples":     {Why: "metrics of the old hardware"},
	"site_samples":          {Why: "metrics of the old hardware"},
	"site_live_samples":     {Why: "metrics of the old hardware"},
	"service_events":        {Why: "service history of the old machine"},
	"scan_runs":             {Why: "scan history"},
	"scan_findings":         {Why: "scan history"},
	"site_deploys":          {Why: "deploy history; numbering starts again at 1"},
	"site_clones":           {Why: "job records"},
	"site_moves":            {Why: "job records"},
	"site_domain_changes":   {Why: "job records"},
	"site_cutovers":         {Why: "CloudPanel cut-over records"},
	"cloudpanel_reports":    {Why: "CloudPanel import records"},
	"cloudpanel_dump_loads": {Why: "CloudPanel import records"},
	"db_remote_jobs":        {Why: "job records"},
	"db_remote_tools":       {Why: "short-lived database tool accounts"},
	"db_tool_sessions":      {Why: "short-lived database tool sessions"},
	"mail_outbox":           {Why: "mail queued on the old server is sent there"},
	"site_mail_log":         {Why: "sent mail of the old server"},

	// Each server's own state of the migration.
	"instance_migration": {Keep: true, Why: "this server's state of the migration, kept by the import"},
}

// TableNames returns the names of the tables of the database, sorted,
// without SQLite's own.
func (s *Store) TableNames(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer func() { _ = rows.Close() }()

	var out []string

	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		out = append(out, name)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	sort.Strings(out)

	return out, nil
}
