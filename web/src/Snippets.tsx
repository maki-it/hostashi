// SPDX-License-Identifier: AGPL-3.0-or-later

import { ListPlus, TextIndent } from "@phosphor-icons/react";
import { type FormEvent, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { formatNginx } from "./nginxFormat";
import { siteType, type Site } from "./sites";
import { Button, Card, CodeBlock, Field, IconButton, Notice } from "./ui";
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

// SnippetSettings shows the custom nginx snippets of a site and edits them.
// They load with the tab, so anyone who may read the site sees them without
// opening the editor. Reverse proxy sites have no files but can pass a path to
// their own target (ADR-0086).
export function SnippetSettings({ site }: { site: Site }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const [saved, setSaved] = useState({ server: "", root: "" });
  const [server, setServer] = useState("");
  const [root, setRoot] = useState("");
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  const [problems, setProblems] = useState<SnippetProblems | null>(null);
  const type = siteType(site);
  const proxy = type === "proxy";
  const passes = proxy || type === "node" || type === "app" || type === "python";
  const target = proxy ? ownTarget(site) : "";

  useEffect(() => {
    let live = true;
    getSnippets(site.name)
      .then((s) => {
        if (!live) return;
        setSaved({ server: s.server, root: s.root });
        setLoaded(true);
      })
      .catch((err: unknown) => live && setError(snippetMessage(err)))
      .finally(() => live && setBusy(false));
    return () => {
      live = false;
    };
  }, [site.name]);

  function edit() {
    setServer(saved.server);
    setRoot(saved.root);
    setProblems(null);
    setDone("");
    setError("");
    setOpen(true);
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
      setSaved({ server: s.server, root: s.root });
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
          loaded && (
            <>
              {saved.server === "" && saved.root === "" ? (
                <p className="ui-hint">{t("siteApp.snippets.empty")}</p>
              ) : (
                <>
                  <SnippetView label={t("siteApp.snippets.server")} value={saved.server} />
                  <SnippetView label={t("siteApp.snippets.root")} value={saved.root} />
                </>
              )}
              <div className="ui-row">
                <Button disabled={busy} onClick={edit}>
                  {t("siteApp.snippets.edit")}
                </Button>
              </div>
            </>
          )
        ) : (
          <form className="ui-stack" onSubmit={(e) => void save(e)} noValidate>
            {target && (
              <div className="ui-stack">
                <p className="ui-flush">
                  {t("siteApp.snippets.ownTarget")} <code className="ui-mono">{target}</code>
                </p>
                <CodeBlock
                  label={t("siteApp.snippets.exampleLabel")}
                  actions={
                    <IconButton
                      label={t("siteApp.snippets.insertExample")}
                      icon={<ListPlus size={18} aria-hidden="true" />}
                      disabled={busy}
                      onClick={() => setServer((v) => (v === "" || v.endsWith("\n") ? v : v + "\n") + proxyExample(target))}
                    />
                  }
                >
                  {proxyExample(target)}
                </CodeBlock>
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

// SnippetView shows one saved snippet read-only, or that the slot is empty.
function SnippetView({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation();
  return (
    <div className="ui-field">
      <h3 className="ui-flush ui-field-label">{label}</h3>
      {value === "" ? (
        <p className="ui-hint">{t("siteApp.snippets.slotEmpty")}</p>
      ) : (
        <pre className="ui-code ui-code-scroll" aria-label={label}>
          {value}
        </pre>
      )}
    </div>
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
  const [unformatted, setUnformatted] = useState(false);
  const lines = problems && problems.length > 0 ? problems.map((p) => t("siteApp.snippets.line", { line: p.line, msg: p.msg })).join(" ") : undefined;

  function format() {
    const out = formatNginx(value);
    setUnformatted(out === null);
    if (out !== null && out !== value) onChange(out);
  }

  return (
    <div className="ui-stack-tight">
      <Field
        label={label}
        hint={hint}
        {...(lines ? { error: lines } : {})}
        actions={
          <IconButton
            label={t("siteApp.snippets.formatLabel", { field: label })}
            icon={<TextIndent size={18} aria-hidden="true" />}
            disabled={value.trim() === ""}
            onClick={format}
          />
        }
      >
        <textarea
          className="ui-input ui-textarea ui-mono"
          value={value}
          onChange={(e) => {
            setUnformatted(false);
            onChange(e.target.value);
          }}
          rows={Math.min(16, Math.max(4, value.split("\n").length + 1))}
          autoComplete="off"
          spellCheck={false}
        />
      </Field>
      {unformatted && (
        <p className="ui-hint ui-flush" role="status">
          {t("siteApp.snippets.formatFailed")}
        </p>
      )}
    </div>
  );
}
