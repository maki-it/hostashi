// SPDX-License-Identifier: AGPL-3.0-or-later

import { useCallback, useEffect, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { formatBytes } from "./format";
import {
  cacheMessage,
  cacheState,
  flushObjectCache,
  getObjectCache,
  setObjectCache,
  setObjectCacheSize,
  sizeChoices,
  wpConfig,
  type ObjectCache,
} from "./objcache";
import { hasAccount, type Site } from "./sites";
import {
  AppliesAtOnce,
  Badge,
  Button,
  Card,
  CopyButton,
  Field,
  Notice,
  Switch,
} from "./ui";
import { getWordPress, type WordPressObjectCache } from "./wordpress";

// How often, and how many times, the card reads WordPress again while
// the panel connects it: a task installs the plugin first.
const pollMs = 3000;
const maxPolls = 40;

type Props = {
  site: Site;
  /** Admins and managers may change the size (ADR-0045). */
  canSize: boolean;
};

// ObjectCacheSettings turns a site's object cache on or off, flushes it,
// and shows how apps connect to it.
export function ObjectCacheSettings({ site, canSize }: Props) {
  const { t } = useTranslation();
  const [c, setC] = useState<ObjectCache | null>(null);
  const [size, setSize] = useState(0);
  const [loadError, setLoadError] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  // wp is how the site's WordPress uses the cache, null for no WordPress.
  const [wp, setWP] = useState<WordPressObjectCache | null>(null);
  const [polls, setPolls] = useState(0);

  const askWP = site.php !== "" && site.state === "active" && hasAccount(site);
  const loadWP = useCallback(async () => {
    if (!askWP) return;
    try {
      const st = await getWordPress(site.name);
      setWP(st.installed && st.objectCache ? st.objectCache : null);
    } catch {
      setWP(null);
    }
  }, [askWP, site.name]);

  useEffect(() => {
    void loadWP();
  }, [loadWP]);

  // While the cache is on and WordPress is not connected yet, read again.
  const connecting = !!c?.enabled && !!wp && !wp.connected && !wp.otherDropIn;
  useEffect(() => {
    if (!connecting || polls >= maxPolls) return;
    const id = setTimeout(() => {
      setPolls((n) => n + 1);
      void loadWP();
    }, pollMs);
    return () => clearTimeout(id);
  }, [connecting, polls, loadWP]);

  const load = useCallback(async () => {
    try {
      const v = await getObjectCache(site.name);
      setC(v);
      setSize(v.memoryMb);
      setLoadError("");
    } catch (err) {
      setLoadError(cacheMessage(err));
    }
  }, [site.name]);

  useEffect(() => {
    void load();
  }, [load]);

  async function act(f: () => Promise<string>) {
    setBusy(true);
    setError("");
    setDone("");
    try {
      setDone(await f());
    } catch (err) {
      setError(cacheMessage(err));
    } finally {
      await load();
      setBusy(false);
    }
  }

  const toggle = (on: boolean) =>
    act(async () => {
      await setObjectCache(site.name, on);
      setPolls(0);
      void loadWP();
      if (!on) return t("siteApp.objectCache.off");
      return wp
        ? t("siteApp.objectCache.onWordPress")
        : t("siteApp.objectCache.on");
    });

  const flush = () =>
    act(async () => {
      await flushObjectCache(site.name);
      return t("siteApp.objectCache.flushed");
    });

  function saveSize(e: FormEvent) {
    e.preventDefault();
    void act(async () => {
      await setObjectCacheSize(site.name, size);
      return c?.enabled
        ? t("siteApp.objectCache.resized", { n: size })
        : t("siteApp.objectCache.sizeLater", { n: size });
    });
  }

  if (loadError) {
    return (
      <Card title={t("siteApp.objectCache.title")}>
        <Notice tone="err" title={loadError} />
      </Card>
    );
  }
  if (!c) {
    return (
      <Card title={t("siteApp.objectCache.title")}>
        <p aria-busy="true">{t("common.status.loading")}</p>
      </Card>
    );
  }

  const state = cacheState(c);

  return (
    <Card title={t("siteApp.objectCache.title")} actions={<AppliesAtOnce />}>
      <div className="ui-stack">
        <p className="ui-row">
          <Badge tone={state.tone}>{state.word}</Badge>
          {c.enabled && c.status && c.status.usedBytes > 0 && (
            <span className="ui-hint ui-flush">
              {t("siteApp.objectCache.used", {
                used: formatBytes(c.status.usedBytes),
                total: c.memoryMb,
              })}
            </span>
          )}
        </p>
        <Switch
          checked={c.enabled}
          disabled={busy || (site.disabled && !c.enabled)}
          onChange={(on) => void toggle(on)}
          hint={t("siteApp.objectCache.switchHint")}
        >
          {t("siteApp.objectCache.switch")}
        </Switch>
        {site.disabled && !c.enabled && (
          <Notice
            tone="warn"
            title={t("siteApp.objectCache.enableSiteFirst")}
          />
        )}
        {c.status?.paused && (
          <Notice tone="warn" title={t("siteApp.objectCache.paused")} />
        )}
        {canSize && (
          <form className="ui-row ui-row-field" onSubmit={saveSize} noValidate>
            <Field label={t("siteApp.objectCache.size")}>
              <select
                className="ui-select"
                value={size}
                onChange={(e) => setSize(Number(e.target.value))}
              >
                {sizeChoices(c).map((n) => (
                  <option key={n} value={n}>
                    {t("siteApp.objectCache.mib", { n })}
                  </option>
                ))}
              </select>
            </Field>
            <Button type="submit" disabled={busy || size === c.memoryMb}>
              {t("siteApp.objectCache.saveSize")}
            </Button>
          </form>
        )}
        {!canSize && (
          <p className="ui-hint">
            {t("siteApp.objectCache.sizeInfo", { n: c.memoryMb })}
          </p>
        )}
        {c.enabled && wp && (
          <WordPressUse wp={wp} slow={connecting && polls >= maxPolls} />
        )}
        {c.enabled && (
          <>
            <Field
              label={t("siteApp.objectCache.socket")}
              hint={t("siteApp.objectCache.socketHint")}
            >
              <input
                className="ui-input ui-mono"
                readOnly
                value={c.socket}
                onFocus={(e) => e.target.select()}
              />
            </Field>
            <div className="ui-row">
              <CopyButton
                text={c.socket}
                label={t("siteApp.objectCache.copySocket")}
              />
              {!wp && (
                <CopyButton
                  text={wpConfig(c.socket)}
                  label={t("siteApp.objectCache.copyWP")}
                />
              )}
            </div>
            {!wp && (
              <Field
                label={t("siteApp.objectCache.wpLabel")}
                hint={t("siteApp.objectCache.wpHint")}
              >
                <textarea
                  className="ui-input ui-textarea ui-mono"
                  readOnly
                  rows={2}
                  value={wpConfig(c.socket)}
                  onFocus={(e) => e.target.select()}
                />
              </Field>
            )}
            <div className="ui-row">
              <Button
                disabled={busy || !!c.status?.paused}
                onClick={() => void flush()}
              >
                {t("siteApp.objectCache.flush")}
              </Button>
            </div>
          </>
        )}
        {error && <Notice tone="err" title={error} />}
        {done && <Notice tone="ok" title={done} />}
      </div>
    </Card>
  );
}

// WordPressUse says how the site's WordPress uses the cache (ADR-0080
// part 5): the panel connects it through Redis Object Cache, unless
// another plugin's drop-in is in place.
function WordPressUse({
  wp,
  slow,
}: {
  wp: WordPressObjectCache;
  slow: boolean;
}) {
  const { t } = useTranslation();
  if (wp.connected)
    return (
      <Notice tone="ok" title={t("siteApp.objectCache.wordpress.connected")} />
    );
  if (wp.otherDropIn) {
    return (
      <Notice
        tone="warn"
        title={t("siteApp.objectCache.wordpress.other", {
          name: wp.otherDropIn,
        })}
      >
        {t("siteApp.objectCache.wordpress.otherHint")}
      </Notice>
    );
  }
  if (slow)
    return (
      <Notice tone="warn" title={t("siteApp.objectCache.wordpress.slow")} />
    );
  return (
    <Notice tone="info" title={t("siteApp.objectCache.wordpress.connecting")} />
  );
}
