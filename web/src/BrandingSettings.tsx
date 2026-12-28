// SPDX-License-Identifier: AGPL-3.0-or-later

import { UploadSimple } from "@phosphor-icons/react";
import { useEffect, useRef, useState, type CSSProperties, type FormEvent } from "react";
import { Trans, useTranslation } from "react-i18next";
import {
  applyBranding,
  defaultName,
  deleteLogo,
  deriveColors,
  getBranding,
  ink,
  maxLogoBytes,
  setBranding,
  uploadLogo,
  validColor,
  type Branding,
  type BrandingSettings,
} from "./branding";
import { areaErrorText } from "./i18n";
import { Button, Card, Field, Notice } from "./ui";

const fieldsOf = (b: Branding): BrandingSettings => ({
  name: b.name,
  color: b.color,
  supportUrl: b.supportUrl,
  imprintUrl: b.imprintUrl,
  privacyUrl: b.privacyUrl,
  hideDocs: b.hideDocs,
});

// The accent of the default look, as an example and the start of the picker.
const sampleColor = "#1f6b55";

const isHttps = (s: string) => /^https:\/\/[^\s"'<>\\`/]+/.test(s);
const isMailto = (s: string) => /^mailto:[^\s"'<>\\`?&%@]+@[^\s"'<>\\`?&%@]+$/.test(s);

/** BrandingSettingsCards set the own brand of the panel (ADR-0104). One brand per server, admins only. */
export function BrandingSettingsCards() {
  const { t } = useTranslation();
  const [cur, setCur] = useState<Branding | null>(null);
  const [f, setF] = useState<BrandingSettings>({ name: "", color: "", supportUrl: "", imprintUrl: "", privacyUrl: "", hideDocs: false });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  const file = useRef<HTMLInputElement>(null);

  useEffect(() => {
    getBranding().then(
      (b) => {
        setCur(b);
        setF(fieldsOf(b));
      },
      (err: unknown) => setError(areaErrorText("branding.errors", err)),
    );
  }, []);

  // run sends a change and shows the answer in the panel around the page.
  async function run(send: () => Promise<Branding>, text: string, keepForm: boolean) {
    setBusy(true);
    setError("");
    setDone("");
    try {
      const b = await send();
      setCur(b);
      if (!keepForm) setF(fieldsOf(b));
      applyBranding(b);
      setDone(text);
    } catch (err) {
      setError(areaErrorText("branding.errors", err));
    } finally {
      setBusy(false);
    }
  }

  const color = f.color.trim().toLowerCase();
  const problems = {
    name: /[<>"]/.test(f.name) ? t("branding.problem.name") : undefined,
    color: color !== "" && !validColor(color) ? t("branding.problem.color") : undefined,
    supportUrl: f.supportUrl.trim() !== "" && !isHttps(f.supportUrl.trim()) && !isMailto(f.supportUrl.trim()) ? t("branding.problem.support") : undefined,
    imprintUrl: f.imprintUrl.trim() !== "" && !isHttps(f.imprintUrl.trim()) ? t("branding.problem.https") : undefined,
    privacyUrl: f.privacyUrl.trim() !== "" && !isHttps(f.privacyUrl.trim()) ? t("branding.problem.https") : undefined,
  };
  const keys = ["name", "color", "supportUrl", "imprintUrl", "privacyUrl"] as const;
  const changed = cur !== null && (f.hideDocs !== cur.hideDocs || keys.some((k) => f[k].trim() !== cur[k]));
  const invalid = keys.some((k) => problems[k] !== undefined);

  function save(e: FormEvent) {
    e.preventDefault();
    if (!changed || invalid) return;
    void run(() => setBranding(f), t("branding.saved"), false);
  }

  function pick(files: FileList | null) {
    const picked = files?.[0];
    if (file.current) file.current.value = "";
    if (!picked) return;
    if (picked.size > maxLogoBytes) {
      setDone("");
      setError(t("branding.errors.too_large"));
      return;
    }
    void run(() => uploadLogo(picked), t("branding.logo.saved"), true);
  }

  const field = (k: "name" | "supportUrl" | "imprintUrl" | "privacyUrl", label: string, hint: string, placeholder: string) => {
    const problem = problems[k];
    return (
      <Field label={label} hint={hint} {...(problem !== undefined && { error: problem })}>
        <input
          className="ui-input"
          value={f[k]}
          placeholder={placeholder}
          maxLength={k === "name" ? 40 : 500}
          spellCheck={false}
          autoComplete="off"
          onChange={(e) => setF({ ...f, [k]: e.target.value })}
        />
      </Field>
    );
  };

  return (
    <>
      <p className="ui-hint ui-flush">{t("branding.intro")}</p>
      {error && <Notice tone="err" title={error} />}
      {done && <Notice tone="ok" title={done} />}
      {cur === null && !error && <p aria-busy="true">{t("branding.loading")}</p>}
      {cur !== null && (
        <>
          <Card title={t("branding.logo.title")}>
            <div className="ui-stack">
              <div className="ui-brand-logo">
                {cur.logo ? (
                  <>
                    {/* On both grounds, so a logo that vanishes on one is noticed. */}
                    <span className="ui-brand-ground" data-ground="light">
                      <img src={cur.logo} alt={t("branding.logo.onLight")} />
                    </span>
                    <span className="ui-brand-ground" data-ground="dark">
                      <img src={cur.logo} alt={t("branding.logo.onDark")} />
                    </span>
                  </>
                ) : (
                  <p className="ui-flush">{t("branding.logo.none")}</p>
                )}
              </div>
              <p className="ui-hint">{t("branding.logo.hint")}</p>
              <div className="ui-row">
                <input ref={file} type="file" hidden aria-label={t("branding.logo.file")} accept=".png,.svg,image/png,image/svg+xml" onChange={(e) => pick(e.target.files)} />
                <Button icon={<UploadSimple size={16} aria-hidden />} disabled={busy} onClick={() => file.current?.click()}>
                  {cur.logo ? t("branding.logo.replace") : t("branding.logo.upload")}
                </Button>
                {cur.logo && (
                  <Button disabled={busy} onClick={() => void run(deleteLogo, t("branding.logo.removed"), true)}>
                    {t("branding.logo.remove")}
                  </Button>
                )}
              </div>
            </div>
          </Card>
          <Card title={t("branding.look.title")}>
            <form className="ui-stack" onSubmit={save} noValidate>
              {field("name", t("branding.name"), t("branding.nameHint"), defaultName)}
              <Field label={t("branding.color")} hint={t("branding.colorHint")} {...(problems.color !== undefined && { error: problems.color })}
                actions={
                  <>
                    <input
                      type="color"
                      className="ui-brand-picker"
                      aria-label={t("branding.pick")}
                      value={validColor(color) ? color : sampleColor}
                      onChange={(e) => setF({ ...f, color: e.target.value })}
                    />
                    {f.color !== "" && (
                      <Button small onClick={() => setF({ ...f, color: "" })}>
                        {t("branding.colorReset")}
                      </Button>
                    )}
                  </>
                }
              >
                <input className="ui-input ui-mono" value={f.color} placeholder={sampleColor} maxLength={7} spellCheck={false} autoComplete="off" onChange={(e) => setF({ ...f, color: e.target.value })} />
              </Field>
              {validColor(color) && <ColorPreview color={color} />}
              {field("supportUrl", t("branding.support"), t("branding.supportHint"), "mailto:support@example.com")}
              {field("imprintUrl", t("branding.imprint"), t("branding.linkHint"), "https://example.com/imprint")}
              {field("privacyUrl", t("branding.privacy"), t("branding.linkHint"), "https://example.com/privacy")}
              <div>
                <label className="ui-check">
                  <input type="checkbox" checked={!f.hideDocs} onChange={(e) => setF({ ...f, hideDocs: !e.target.checked })} />
                  {t("branding.docs")}
                </label>
                <p className="ui-hint">{t("branding.docsHint")}</p>
              </div>
              <div className="ui-row">
                <Button type="submit" variant="primary" disabled={busy || !changed || invalid}>
                  {busy ? t("common.status.saving") : t("branding.save")}
                </Button>
              </div>
            </form>
          </Card>
        </>
      )}
    </>
  );
}

// ColorPreview shows the main button, a link and the marker in both
// schemes, and says when a colour was shifted to stay readable.
function ColorPreview({ color }: { color: string }) {
  const { t } = useTranslation();
  const c = deriveColors(color);
  const shifted = [c.light !== color && t("branding.preview.light"), c.dark !== color && t("branding.preview.dark")].filter(Boolean);
  const sample = (ground: "light" | "dark", accent: string, on: string) => (
    <div className="ui-brand-sample" data-ground={ground} style={{ "--sample": accent, "--on-sample": on } as CSSProperties}>
      <span className="ui-brand-sample-button">{t("branding.preview.button")}</span>
      <span className="ui-brand-sample-link">{t("branding.preview.link")}</span>
      <code>{accent}</code>
    </div>
  );
  return (
    <div className="ui-brand-preview">
      <div className="ui-brand-samples" role="group" aria-label={t("branding.preview.title")}>
        {sample("light", c.light, "#ffffff")}
        {sample("dark", c.dark, ink)}
      </div>
      {shifted.length > 0 && (
        <p className="ui-hint">
          <Trans i18nKey="branding.preview.shifted" values={{ schemes: shifted.join(t("branding.preview.and")), color }} components={{ code: <code /> }} />
        </p>
      )}
    </div>
  );
}
