// SPDX-License-Identifier: AGPL-3.0-or-later

// The S3 part of the backup target (ADR-0081): provider presets, the
// fields of an S3 target and the connection test. A preset only fills in
// the form; the agent stores an S3 target, never a provider.

import { useEffect, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { backupMessage, getTest, poll, startTest, type BackupTest, type S3Target, type Target } from "./backups";
import { Button, Field, Notice, type NoticeTone } from "./ui";

export const presets = ["aws", "hetzner", "backblaze", "wasabi", "r2", "selfHosted", "other"] as const;
export type Preset = (typeof presets)[number];

type PresetValues = { endpoint: string; region: string; bucketLookup: "auto" | "path"; placeholder: string };

// What a preset fills in. An endpoint with a part only the administrator
// knows stays empty and shows the pattern as placeholder.
const presetValues: Record<Preset, PresetValues> = {
  aws: { endpoint: "s3.eu-central-1.amazonaws.com", region: "eu-central-1", bucketLookup: "auto", placeholder: "s3.eu-central-1.amazonaws.com" },
  hetzner: { endpoint: "fsn1.your-objectstorage.com", region: "fsn1", bucketLookup: "auto", placeholder: "fsn1.your-objectstorage.com" },
  backblaze: { endpoint: "", region: "", bucketLookup: "auto", placeholder: "s3.eu-central-003.backblazeb2.com" },
  wasabi: { endpoint: "s3.eu-central-1.wasabisys.com", region: "eu-central-1", bucketLookup: "auto", placeholder: "s3.eu-central-1.wasabisys.com" },
  r2: { endpoint: "", region: "auto", bucketLookup: "auto", placeholder: "account-id.r2.cloudflarestorage.com" },
  selfHosted: { endpoint: "", region: "", bucketLookup: "path", placeholder: "s3.example.com:9000" },
  other: { endpoint: "", region: "", bucketLookup: "auto", placeholder: "s3.example.com" },
};

/** presetOf guesses the preset of a saved target from its endpoint. */
export function presetOf(s3?: S3Target): Preset {
  const e = (s3?.endpoint ?? "").toLowerCase();
  if (!s3 || e === "") return "hetzner";
  if (e.endsWith(".amazonaws.com")) return "aws";
  if (e.endsWith(".your-objectstorage.com")) return "hetzner";
  if (e.endsWith(".backblazeb2.com")) return "backblaze";
  if (e.endsWith(".wasabisys.com")) return "wasabi";
  if (e.endsWith(".r2.cloudflarestorage.com")) return "r2";
  if (s3.caCert || s3.bucketLookup === "path") return "selfHosted";
  return "other";
}

export type S3Form = {
  endpoint: string;
  bucket: string;
  prefix: string;
  region: string;
  bucketLookup: "auto" | "dns" | "path";
  accessKeyId: string;
  secret: string;
  caCert: string;
};

export function s3Form(s3?: S3Target): S3Form {
  const p = presetValues[presetOf(s3)];
  return {
    endpoint: s3?.endpoint ?? p.endpoint,
    bucket: s3?.bucket ?? "",
    prefix: s3?.prefix ?? "hostashi",
    region: s3?.region ?? p.region,
    bucketLookup: s3?.bucketLookup || (s3 ? "auto" : p.bucketLookup),
    accessKeyId: s3?.accessKeyId ?? "",
    secret: "",
    caCert: s3?.caCert ?? "",
  };
}

/** s3Target turns the form into the target the API takes; an empty secret keeps the stored one. */
export function s3Target(f: S3Form): Target {
  const s3: S3Target = {
    endpoint: f.endpoint.trim().toLowerCase().replace(/^https:\/\//, "").replace(/\/+$/, ""),
    bucket: f.bucket.trim(),
    accessKeyId: f.accessKeyId.trim(),
  };
  const prefix = f.prefix.trim().replace(/^\/+|\/+$/g, "");
  if (prefix) s3.prefix = prefix;
  if (f.region.trim()) s3.region = f.region.trim();
  if (f.bucketLookup !== "auto") s3.bucketLookup = f.bucketLookup;
  if (f.secret) s3.secretAccessKey = f.secret;
  if (f.caCert.trim()) s3.caCert = f.caCert.trim() + "\n";
  return { kind: "s3", user: "", host: "", port: 0, path: "", s3 };
}

type FieldsProps = {
  form: S3Form;
  onChange: (f: S3Form) => void;
  preset: Preset;
  onPreset: (p: Preset) => void;
  /** A secret is stored for the saved access key ID. */
  secretSet: boolean;
  savedKeyId: string;
};

/** S3Fields is the S3 part of the target form. */
export function S3Fields({ form, onChange, preset, onPreset, secretSet, savedKeyId }: FieldsProps) {
  const { t } = useTranslation();
  const set = (patch: Partial<S3Form>) => onChange({ ...form, ...patch });
  const keepsSecret = secretSet && form.accessKeyId.trim() === savedKeyId && savedKeyId !== "";
  const [ownCA, setOwnCA] = useState(form.caCert !== "");

  function choose(p: Preset) {
    const v = presetValues[p];
    onPreset(p);
    set({ endpoint: v.endpoint, region: v.region, bucketLookup: v.bucketLookup });
    if (p === "selfHosted") setOwnCA(true);
  }

  return (
    <div className="ui-stack">
      <div className="ui-narrow">
        <Field label={t("backups.s3.provider")} hint={<Trans i18nKey={`backups.s3.presetHint.${preset}`} components={{ code: <code /> }} />}>
          <select className="ui-select" value={preset} onChange={(e) => choose(e.target.value as Preset)}>
            {presets.map((p) => (
              <option key={p} value={p}>
                {t(`backups.s3.presets.${p}`)}
              </option>
            ))}
          </select>
        </Field>
      </div>
      <div className="ui-fields ui-fields-s3">
        <Field label={t("backups.s3.endpoint")} hint={t("backups.s3.endpointHint")}>
          <input
            className="ui-input ui-mono"
            value={form.endpoint}
            onChange={(e) => set({ endpoint: e.target.value })}
            required
            placeholder={presetValues[preset].placeholder}
            autoComplete="off"
            spellCheck={false}
          />
        </Field>
        <Field label={t("backups.s3.region")} hint={t("backups.s3.regionHint")}>
          <input className="ui-input ui-mono" value={form.region} onChange={(e) => set({ region: e.target.value })} autoComplete="off" spellCheck={false} />
        </Field>
      </div>
      <div className="ui-fields ui-fields-s3">
        <Field label={t("backups.s3.bucket")} hint={t("backups.s3.bucketHint")}>
          <input className="ui-input ui-mono" value={form.bucket} onChange={(e) => set({ bucket: e.target.value })} required autoComplete="off" spellCheck={false} />
        </Field>
        <Field label={t("backups.s3.prefix")} hint={t("backups.s3.prefixHint")}>
          <input className="ui-input ui-mono" value={form.prefix} onChange={(e) => set({ prefix: e.target.value })} autoComplete="off" spellCheck={false} />
        </Field>
      </div>
      <div className="ui-fields ui-fields-s3">
        <Field label={t("backups.s3.accessKeyId")}>
          <input className="ui-input ui-mono" value={form.accessKeyId} onChange={(e) => set({ accessKeyId: e.target.value })} required autoComplete="off" spellCheck={false} />
        </Field>
        <Field label={t("backups.s3.secret")} hint={keepsSecret ? t("backups.s3.secretKeep") : t("backups.s3.secretHint")}>
          <input
            className="ui-input ui-mono"
            type="password"
            value={form.secret}
            onChange={(e) => set({ secret: e.target.value })}
            required={!keepsSecret}
            placeholder={keepsSecret ? "••••••••" : ""}
            autoComplete="new-password"
            spellCheck={false}
          />
        </Field>
      </div>
      <div className="ui-narrow">
        <Field label={t("backups.s3.lookup")} hint={t("backups.s3.lookupHint")}>
          <select className="ui-select" value={form.bucketLookup} onChange={(e) => set({ bucketLookup: e.target.value as S3Form["bucketLookup"] })}>
            <option value="auto">{t("backups.s3.lookupAuto")}</option>
            <option value="dns">{t("backups.s3.lookupDns")}</option>
            <option value="path">{t("backups.s3.lookupPath")}</option>
          </select>
        </Field>
      </div>
      <label className="ui-check">
        <input
          type="checkbox"
          checked={ownCA}
          onChange={(e) => {
            setOwnCA(e.target.checked);
            if (!e.target.checked) set({ caCert: "" });
          }}
        />
        {t("backups.s3.ownCA")}
      </label>
      {ownCA && (
        <div className="ui-wide">
          <Field label={t("backups.s3.caCert")} hint={t("backups.s3.caCertHint")}>
            <textarea
              className="ui-input ui-textarea ui-mono"
              rows={5}
              value={form.caCert}
              onChange={(e) => set({ caCert: e.target.value })}
              spellCheck={false}
            />
          </Field>
        </div>
      )}
    </div>
  );
}

const resultTone = (r?: string): NoticeTone => (r === "ready" || r === "empty" ? "ok" : "err");

type TestProps = {
  /** The target to test before it is saved (S3 only); undefined tests the saved one. */
  candidate?: Target | undefined;
  /** Why no test can run now, or "" when it can. */
  blocked: string;
};

/** TestConnection runs hostashi-backup-test.service and shows its result. */
export function TestConnection({ candidate, blocked }: TestProps) {
  const { t } = useTranslation();
  const [test, setTest] = useState<BackupTest | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const alive = useRef(true);
  useEffect(() => {
    // Set again on mount: React's strict mode mounts twice.
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  async function run() {
    setBusy(true);
    setError("");
    setTest(null);
    try {
      await startTest(candidate);
      const done = await poll(getTest, (v) => !alive.current || !v.running, 2000, 75);
      if (alive.current) setTest(done);
    } catch (err) {
      if (alive.current) setError(backupMessage(err));
    } finally {
      if (alive.current) setBusy(false);
    }
  }

  const result = test && !test.running ? (test.result ?? "error") : "";
  return (
    <div className="ui-stack-tight" aria-live="polite">
      <div className="ui-row">
        <Button type="button" disabled={busy || blocked !== ""} onClick={() => void run()}>
          {busy ? t("backups.test.running") : t("backups.test.button")}
        </Button>
        {blocked && <span className="ui-hint">{blocked}</span>}
      </div>
      {error && <Notice tone="err" title={error} />}
      {result && (
        <Notice tone={resultTone(result)} title={t(`backups.test.results.${result}`)}>
          {test?.message ? (
            <p>
              <code>{test.message}</code>
            </p>
          ) : undefined}
        </Notice>
      )}
    </div>
  );
}
