// SPDX-License-Identifier: AGPL-3.0-or-later

// Bulk actions in the list of sites (ADR-0100): the bar above the table
// while sites are selected, and the panel of the chosen action. Each action
// calls the route of one site for every selected site; sites it does not
// fit are skipped with the reason.

import { useEffect, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { ApiError } from "./api";
import { getSiteRun, runSiteBackup } from "./backups";
import { BulkSkip, type BulkItem } from "./bulk";
import { renewCert, siteCertBase } from "./certs";
import i18n from "./i18n";
import { listPresets, setSitePreset, type Preset } from "./limits";
import { flushObjectCache } from "./objcache";
import { purgePageCache } from "./pagecache";
import { setMaintenance } from "./pages";
import { startScan } from "./scan";
import { hasAccount, phpChoices, setDisabled, setPHP, siteLabel, siteMessage, type PHPVersions, type Site } from "./sites";
import { flushTYPO3Caches } from "./typo3";
import { applyLabel, BulkChooser, BulkPanel, Button, Menu, SelectionBar, type MenuItem } from "./ui";

/** How often a running backup of one site is asked for its state. */
const backupPoll = 3000;

/** The actions of the bar. php and preset first ask for their value. */
export type SiteBulkAction = "backup" | "pagecache" | "objectcache" | "typo3cache" | "php" | "maintenanceOn" | "maintenanceOff" | "scan" | "renew" | "disable" | "enable" | "preset";

const active = (s: Site) => s.state === "active";

/** skipReason says why an action leaves out a site, or undefined if it fits (ADR-0100 point 2). */
export function skipReason(action: SiteBulkAction, s: Site, value = ""): string | undefined {
  if (!active(s)) return i18n.t("sites.bulk.skip.notActive");
  switch (action) {
    case "backup":
    case "scan":
      return hasAccount(s) ? undefined : i18n.t("sites.bulk.skip.noFiles");
    case "pagecache":
    case "objectcache":
    case "typo3cache":
      return s.php ? undefined : i18n.t("sites.bulk.skip.noPHP");
    case "php":
      if (!s.php) return i18n.t("sites.bulk.skip.noPHP");
      return s.php === value ? i18n.t("sites.bulk.skip.samePHP", { version: value }) : undefined;
    case "maintenanceOn":
      return s.maintenance.enabled ? i18n.t("sites.bulk.skip.maintenanceOn") : undefined;
    case "maintenanceOff":
      return s.maintenance.enabled ? undefined : i18n.t("sites.bulk.skip.maintenanceOff");
    case "renew":
      return s.tls.enabled ? undefined : i18n.t("sites.bulk.skip.noHTTPS");
    case "disable":
      return s.disabled ? i18n.t("sites.bulk.skip.disabled") : undefined;
    case "enable":
      return s.disabled ? undefined : i18n.t("sites.bulk.skip.enabled");
    case "preset":
      return hasAccount(s) ? undefined : i18n.t("sites.bulk.skip.noFiles");
  }
}

/** The roles that may run an action on their sites (ADR-0035, ADR-0088), as the server checks them. */
export function allowed(action: SiteBulkAction, role: string): boolean {
  if (action === "preset") return role === "admin" || role === "manager";
  if (action === "renew" || action === "disable" || action === "enable") return role !== "user";
  return true;
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** backupOne starts the backup of a site and waits until it ends: the agent backs up one site at a time. */
async function backupOne(s: Site, wait = backupPoll): Promise<void> {
  let run;
  try {
    run = await runSiteBackup(s.name);
  } catch (err) {
    if (err instanceof ApiError && (err.code === "backup_too_soon" || err.code === "site_excluded")) throw new BulkSkip(siteMessage(err));
    throw err;
  }
  while (run.state === "queued" || run.state === "running") {
    await sleep(wait);
    run = await getSiteRun(run.id);
  }
  if (run.state === "failed") throw new Error(run.error || i18n.t("sites.bulk.backupFailed"));
}

/** skipIf turns the answers of the server that mean "does not apply here" into a skip. */
const skipIf =
  (codes: string[]) =>
  async (p: Promise<unknown>): Promise<void> => {
    try {
      await p;
    } catch (err) {
      if (err instanceof ApiError && codes.includes(err.code)) throw new BulkSkip(siteMessage(err));
      throw err;
    }
  };

/** runOf is what an action does for one site. */
export function runOf(action: SiteBulkAction, value: string, wait?: number): (s: Site) => Promise<unknown> {
  switch (action) {
    case "backup":
      return (s) => backupOne(s, wait);
    case "pagecache":
      return (s) => skipIf(["invalid_argument"])(purgePageCache(s.name));
    case "objectcache":
      return (s) => skipIf(["object_cache_off", "object_cache_unavailable"])(flushObjectCache(s.name));
    case "typo3cache":
      return (s) => skipIf(["typo3_missing", "typo3_busy", "typo3_unavailable"])(flushTYPO3Caches(s.name));
    case "php":
      return (s) => setPHP(s.name, value);
    case "maintenanceOn":
      return (s) => setMaintenance(s.name, { ...s.maintenance, enabled: true });
    case "maintenanceOff":
      return (s) => setMaintenance(s.name, { ...s.maintenance, enabled: false });
    case "scan":
      return (s) => skipIf(["scan_running", "scan_off", "scan_unavailable"])(startScan(s.name));
    case "renew":
      return (s) => skipIf(["renew_too_soon"])(renewCert(siteCertBase(s.name)));
    case "disable":
      return (s) => setDisabled(s.name, true);
    case "enable":
      return (s) => setDisabled(s.name, false);
    case "preset":
      return (s) => setSitePreset(s.name, value);
  }
}

/** bulkError is the text of a failed site: the API's error, or the error of a backup run as the server reported it. */
const bulkError = (err: unknown) => (err instanceof Error && !(err instanceof ApiError) && !(err instanceof TypeError) ? err.message : siteMessage(err));

type Props = {
  picked: Site[];
  role: string;
  php: PHPVersions | null;
  /** Ends the run: keeps the failed sites selected. */
  onClose: (failed: string[]) => void;
  onClear: () => void;
  /** Reads the list again after a run. */
  onFinished: () => void;
  /** Poll interval of backups, for tests. */
  backupWait?: number;
};

/** SiteBulk is the bar and the panel of bulk actions in the list of sites. */
export function SiteBulk({ picked, role, php, onClose, onClear, onFinished, backupWait }: Props) {
  const { t: tr } = useTranslation();
  const [action, setAction] = useState<SiteBulkAction | null>(null);
  const [choosing, setChoosing] = useState<"php" | "preset" | null>(null);
  const [value, setValue] = useState("");
  const [presets, setPresets] = useState<Preset[] | null>(null);
  // The sites of a run stay as they were when it started, while the list
  // reads its sites again.
  const [items, setItems] = useState<BulkItem<Site>[]>([]);

  useEffect(() => {
    if (choosing !== "preset" || presets !== null) return;
    listPresets().then(
      (r) => setPresets(r.presets),
      () => setPresets([]),
    );
  }, [choosing, presets]);

  const fits = (a: SiteBulkAction, v = "") => picked.filter((s) => skipReason(a, s, v) === undefined).length;
  const start = (a: SiteBulkAction, v = "") => {
    setItems(picked.map((s) => ({ key: s.name, label: siteLabel(s), row: s, ...(skipReason(a, s, v) !== undefined && { skip: skipReason(a, s, v)! }) })));
    setValue(v);
    setChoosing(null);
    setAction(a);
  };
  const button = (a: SiteBulkAction, label: string, variant?: "primary") =>
    allowed(a, role) && (
      <Button small {...(variant && { variant })} disabled={fits(a) === 0 || action !== null} onClick={() => start(a)}>
        {applyLabel(label, fits(a), picked.length)}
      </Button>
    );

  const more: MenuItem[] = (
    [
      ["objectcache", tr("sites.bulk.objectcache")],
      ["typo3cache", tr("sites.bulk.typo3cache")],
      ["maintenanceOn", tr("sites.bulk.maintenanceOn")],
      ["maintenanceOff", tr("sites.bulk.maintenanceOff")],
      ["scan", tr("sites.bulk.scan")],
      ["renew", tr("sites.bulk.renew")],
      ["preset", tr("sites.bulk.preset")],
      ["enable", tr("sites.bulk.enable")],
      ["disable", tr("sites.bulk.disable")],
    ] as const
  )
    .filter(([a]) => allowed(a, role) && (a === "preset" || fits(a) > 0))
    .map(([a, label]) => ({
      label: a === "preset" ? label : applyLabel(label, fits(a), picked.length),
      ...(a === "disable" && { danger: true }),
      onSelect: () => (a === "preset" ? setChoosing("preset") : start(a)),
    }));

  let panel: ReactNode = null;
  if (choosing !== null && action === null) {
    const choices = choosing === "php" ? phpChoices(php).map((v) => ({ value: v, label: v })) : presets === null ? null : presets.map((p) => ({ value: p.name, label: p.name }));
    panel = (
      <BulkChooser
        key={choosing}
        title={tr(choosing === "php" ? "sites.bulk.php" : "sites.bulk.preset")}
        label={tr(choosing === "php" ? "sites.bulk.phpVersion" : "sites.bulk.presetName")}
        hint={choosing === "php" ? tr("sites.bulk.phpHint") : tr("sites.bulk.presetHint")}
        choices={choices}
        fits={(v) => fits(choosing, v)}
        count={picked.length}
        onStart={(v) => start(choosing, v)}
        onCancel={() => setChoosing(null)}
      />
    );
  } else if (action !== null) {
    const confirm = action === "disable" ? tr("sites.bulk.phrase", { count: items.filter((i) => i.skip === undefined).length }) : undefined;
    panel = (
      <BulkPanel
        key={action + value}
        title={tr(`sites.bulk.titles.${action}`, { value })}
        items={items}
        run={runOf(action, value, backupWait)}
        errorText={bulkError}
        {...(action === "backup" && { concurrency: 1, note: <p className="ui-hint ui-flush">{tr("sites.bulk.backupNote")}</p> })}
        {...(action === "disable" && { note: <p className="ui-hint ui-flush">{tr("sites.bulk.disableNote")}</p> })}
        {...(confirm !== undefined && { confirm, confirmButton: tr("sites.bulk.disableButton", { count: items.filter((i) => i.skip === undefined).length }) })}
        auditLink={role === "admin" || role === "manager"}
        onFinished={onFinished}
        onClose={(failed) => {
          setAction(null);
          onClose(failed);
        }}
      />
    );
  }

  return (
    <>
      <SelectionBar label={tr("sites.bulk.bar")} count={picked.length} onClear={onClear}>
        {button("backup", tr("sites.bulk.backup"), "primary")}
        {button("pagecache", tr("sites.bulk.pagecache"))}
        <Button small disabled={fits("php") === 0 || action !== null || phpChoices(php).length === 0} onClick={() => setChoosing("php")}>
          {applyLabel(tr("sites.bulk.php"), fits("php"), picked.length)}
        </Button>
        {more.length > 0 && action === null && <Menu label={tr("sites.bulk.more")} button={tr("sites.bulk.more")} buttonClass="ui-btn ui-btn-sm" items={more} />}
      </SelectionBar>
      {panel}
    </>
  );
}
