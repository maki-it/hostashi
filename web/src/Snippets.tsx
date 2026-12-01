// SPDX-License-Identifier: AGPL-3.0-or-later

import { type FormEvent, useState } from "react";
import { useTranslation } from "react-i18next";
import { siteType, type Site } from "./sites";
import { Button, Card, Field, Notice } from "./ui";
import {
  getSnippets,
  setSnippets,
  sizeProblem,
  snippetMessage,
  snippetProblems,
  type SnippetProblem,
  type SnippetProblems,
} from "./snippets";

// ownTarget is the base of a reverse proxy site's target ("scheme://host[:port]"),
// as the snippet check matches it (ADR-0086); "" when there is none.
export function ownTarget(site: Site): string {
  const m = /^(https?:\/\/[^/?#]+)/i.exec(site.proxy?.target ?? "");
  return m ? m[1]! : "";
}

// proxyExample is a WebSocket path with a long timeout to the own target.
export const proxyExample = (target: string) => `location /ws/ {\n    proxy_pass ${target};\n    proxy_read_timeout 1h;\n}\n`;

// SnippetSettings edits the custom nginx snippets of a site. They load only
// when opened: most sites never need them. Reverse proxy sites have no files
// but can pass a path to their own target (ADR-0086).
export function SnippetSettings({ site }: { site: Site }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [server, setServer] = useState("");
  const [root, setRoot] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  const [problems, setProblems] = useState<SnippetProblems | null>(null);
  const type = siteType(site);
  const proxy = type === "proxy";
  const passes = proxy || type === "node" || type === "app" || type === "python";
  const target = proxy ? ownTarget(site) : "";

  async function load() {
    setBusy(true);
    setError("");
    try {
      const s = await getSnippets(site.name);
      setServer(s.server);
      setRoot(s.root);
      setOpen(true);
    } catch (err) {
      setError(snippetMessage(err));
    } finally {
      setBusy(false);
    }
  }

  async function save(e: FormEvent) {
    e.preventDefault();
    const problem = sizeProblem({ server, root });
    if (problem) {
      setError(problem);
      setDone("");
      return;
    }
    setBusy(true);
    setError("");
    setDone("");
    setProblems(null);
    try {
      const s = await setSnippets(site.name, { server, root });
      setServer(s.server);
      setRoot(s.root);
      setDone(s.server === "" && s.root === "" ? t("siteApp.snippets.none") : t("siteApp.snippets.saved"));
    } catch (err) {
      setProblems(snippetProblems(err));
      setError(snippetMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card title={t("siteApp.snippets.title")}>
      <div className="ui-stack">
        <p className="ui-flush">{t(proxy ? "siteApp.snippets.introProxy" : "siteApp.snippets.intro")}</p>
        {!open ? (
          <div className="ui-row">
            <Button disabled={busy} onClick={() => void load()}>
              {t("siteApp.snippets.edit")}
            </Button>
          </div>
        ) : (
          <form className="ui-stack" onSubmit={(e) => void save(e)} noValidate>
            {target && (
              <div className="ui-stack">
                <p className="ui-flush">
                  {t("siteApp.snippets.ownTarget")} <code className="ui-mono">{target}</code>
                </p>
                <pre className="ui-code" aria-label={t("siteApp.snippets.exampleLabel")}>
                  {proxyExample(target)}
                </pre>
                <div className="ui-row">
                  <Button disabled={busy} onClick={() => setServer((v) => (v === "" || v.endsWith("\n") ? v : v + "\n") + proxyExample(target))}>
                    {t("siteApp.snippets.insertExample")}
                  </Button>
                </div>
              </div>
            )}
            <SnippetField label={t("siteApp.snippets.server")} hint={t("siteApp.snippets.serverHint")} value={server} onChange={setServer} problems={problems?.server} />
            <SnippetField
              label={t("siteApp.snippets.root")}
              hint={t(passes ? "siteApp.snippets.rootHintProxy" : "siteApp.snippets.rootHint")}
              value={root}
              onChange={setRoot}
              problems={problems?.root}
            />
            <div className="ui-row">
              <Button variant="primary" type="submit" disabled={busy}>
                {t("siteApp.snippets.save")}
              </Button>
              <Button disabled={busy} onClick={() => setOpen(false)}>
                {t("siteApp.snippets.close")}
              </Button>
            </div>
          </form>
        )}
        {error && <Notice tone="err" title={error} />}
        {done && <Notice tone="ok" title={done} />}
      </div>
    </Card>
  );
}

export function SnippetField({
  label,
  hint,
  value,
  onChange,
  problems,
}: {
  label: string;
  hint: string;
  value: string;
  onChange: (v: string) => void;
  problems?: SnippetProblem[] | undefined;
}) {
  const { t } = useTranslation();
  const lines = problems && problems.length > 0 ? problems.map((p) => t("siteApp.snippets.line", { line: p.line, msg: p.msg })).join(" ") : undefined;
  return (
    <Field label={label} hint={hint} {...(lines ? { error: lines } : {})}>
      <textarea
        className="ui-input ui-textarea ui-mono"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        rows={Math.min(16, Math.max(4, value.split("\n").length + 1))}
        autoComplete="off"
        spellCheck={false}
      />
    </Field>
  );
}
