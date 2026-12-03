// SPDX-License-Identifier: AGPL-3.0-or-later

// WordPress quick install of a PHP site (ADR-0069): types and API calls.

import { ApiError, request } from "./api";
import i18n from "./i18n";

export type WordPressState = "none" | "running" | "succeeded" | "failed";

export type WordPressStatus = {
  state: WordPressState;
  error?: string;
  log?: string;
  // The document root now: whether it holds WordPress, whether it is
  // empty, and the database its wp-config.php names.
  installed?: boolean;
  empty?: boolean;
  database?: string;
  // config: the document root has a wp-config.php; dbUser and dbHost are
  // DB_USER and DB_HOST from it. The password is never read.
  config?: boolean;
  dbUser?: string;
  dbHost?: string;
  // The real cron of an installed WordPress (ADR-0080): enabled is
  // DISABLE_WP_CRON in wp-config.php; jobId is the cron job of the panel
  // that follows it.
  cron?: WordPressCron;
  // How an installed WordPress uses the site's object cache (ADR-0080):
  // connected through Redis Object Cache, or another plugin's drop-in
  // that the panel leaves alone.
  objectCache?: WordPressObjectCache;
  // The rewrite of the addresses after a domain change, while it is due
  // or after it failed (ADR-0080).
  rewrite?: WordPressRewrite;
};

// WordPressRewrite: from, the old primary domain, becomes url. A failed
// one has the error and the dump written before it.
export type WordPressRewrite = {
  from: string;
  url: string;
  requestedAt: string;
  error?: string;
  dump?: string;
  failedAt?: string;
};

export type WordPressObjectCache = { connected: boolean; otherDropIn?: string };

export type WordPressCron = {
  enabled: boolean;
  jobId?: number;
  paused?: boolean;
};

export type WordPressInput = {
  locale: string;
  title: string;
  adminUser: string;
  adminEmail: string;
  adminPassword?: string;
  discourage?: boolean;
};

export type WordPressStart = WordPressStatus & {
  database: string;
  // Set only when the panel generated it; shown once.
  adminPassword?: string;
  // The old WordPress database a reinstall dropped.
  droppedDatabase?: string;
};

export const wpLocales: { value: string; label: string }[] = [
  { value: "en_US", label: "English (United States)" },
  { value: "de_DE", label: "Deutsch" },
];

const path = (site: string) => `/sites/${encodeURIComponent(site)}/wordpress`;

export function getWordPress(site: string): Promise<WordPressStatus> {
  return request<WordPressStatus>("GET", path(site));
}

// retryWordPressRewrite runs a failed rewrite again.
export function retryWordPressRewrite(site: string): Promise<void> {
  return request<void>("POST", path(site) + "/rewrite/retry");
}

// dismissWordPressRewrite drops it.
export function dismissWordPressRewrite(site: string): Promise<void> {
  return request<void>("DELETE", path(site) + "/rewrite");
}

export function installWordPress(
  site: string,
  input: WordPressInput,
): Promise<WordPressStart> {
  return request<WordPressStart>("POST", path(site), input);
}

// reinstallWordPress empties the document root and installs a new
// WordPress; confirm is the site's name.
export function reinstallWordPress(
  site: string,
  input: WordPressInput,
  confirm: string,
): Promise<WordPressStart> {
  return request<WordPressStart>("POST", path(site) + "/reinstall", {
    ...input,
    confirm,
  });
}

// WordPressDatabase is a started change of wp-config.php's database;
// backup is the copy of the previous file, relative to the site's home.
export type WordPressDatabase = { state: WordPressState; database: string; user: string; host: string; backup: string };

// setWordPressDatabase writes a database of the site and a new password of
// its user into the site's wp-config.php; the run is read like an install.
export function setWordPressDatabase(site: string, database: string, user: string): Promise<WordPressDatabase> {
  return request<WordPressDatabase>("POST", path(site) + "/database", { database, user });
}

export function wordPressMessage(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === "wordpress_unavailable" || err.code === "not_found")
      return i18n.t(`sites.wordpress.errors.${err.code}`);
    if (err.code === "invalid_argument")
      return err.message
        .replace(/^hosting: invalid input: (wordpress: )?/, "")
        .replace(/^./, (c) => c.toUpperCase())
        .replace(/\.?$/, ".");
    if (/not empty/.test(err.message))
      return i18n.t("sites.wordpress.errors.notEmpty");
    return err.message
      .replace(/^wpunit: /, "")
      .replace(/^./, (c) => c.toUpperCase());
  }
  return i18n.t("sites.wordpress.errors.generic");
}

// WordPress overview (ADR-0080): what WP-CLI read from the site's own
// WordPress. Every value comes from the site and wordpress.org; the panel
// checked its form, React escapes it.

export type WPItem = {
  name: string;
  title?: string;
  status: string;
  version?: string;
  update?: string;
  autoUpdate?: boolean;
};

export type WPOverview = {
  version: string;
  coreUpdate?: string;
  plugins: WPItem[];
  themes: WPItem[];
  skipped?: number;
};

// What an update did to one item; core is named "wordpress".
export type WPUpdateItem = {
  kind: "core" | "plugin" | "theme";
  name: string;
  oldVersion?: string;
  newVersion?: string;
  error?: string;
};

export type WPUpdateResult = {
  // The dump written before the update.
  dump: string;
  items: WPUpdateItem[];
};

export type WordPressTask = {
  kind?: "inspect" | "update" | "restore" | "auto-updates" | string;
  state: WordPressState;
  started?: string;
  error?: string;
  log?: string;
  update?: WPUpdateResult;
};

export type WordPressOverviewStatus = {
  overview?: WPOverview;
  checked?: string;
  updates: number;
  // No overview yet, or older than six hours: read it again.
  stale: boolean;
  task: WordPressTask;
};

export function getWordPressOverview(
  site: string,
): Promise<WordPressOverviewStatus> {
  return request<WordPressOverviewStatus>("GET", path(site) + "/overview");
}

export function refreshWordPressOverview(site: string): Promise<WordPressTask> {
  return request<WordPressTask>("POST", path(site) + "/overview/refresh");
}

// What an update updates: plugins and themes by slug, or ["all"].
export type WordPressUpdate = {
  core?: boolean;
  plugins?: string[];
  themes?: string[];
};

// updateWordPress writes a dump of the site's database first, then
// updates; the overview's task follows it.
export function updateWordPress(
  site: string,
  u: WordPressUpdate,
): Promise<WordPressTask> {
  return request<WordPressTask>("POST", path(site) + "/update", u);
}

// setWordPressAutoUpdates turns WordPress's own auto-updates of the
// named plugins or themes on or off; the overview's task follows it.
export function setWordPressAutoUpdates(
  site: string,
  a: { plugins?: string[]; themes?: string[]; enable: boolean },
): Promise<WordPressTask> {
  return request<WordPressTask>("POST", path(site) + "/auto-updates", a);
}

// A dump an update wrote, newest first.
export type WPDump = { name: string; time: string; size: number };

export async function listWordPressDumps(site: string): Promise<WPDump[]> {
  return (await request<{ dumps: WPDump[] }>("GET", path(site) + "/dumps"))
    .dumps;
}

// restoreWordPressDump loads a dump back into the site's database;
// confirm is the site's name.
export function restoreWordPressDump(
  site: string,
  dump: string,
  confirm: string,
): Promise<WordPressTask> {
  return request<WordPressTask>(
    "POST",
    path(site) + "/dumps/" + encodeURIComponent(dump) + "/restore",
    { confirm },
  );
}

// setWordPressCron sets or deletes DISABLE_WP_CRON with a task; the cron
// job of the panel follows the constant.
export function setWordPressCron(
  site: string,
  enabled: boolean,
): Promise<WordPressTask> {
  return request<WordPressTask>("PUT", path(site) + "/cron", { enabled });
}
