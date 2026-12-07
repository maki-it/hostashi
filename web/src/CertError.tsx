// SPDX-License-Identifier: AGPL-3.0-or-later

import type { TFunction } from "i18next";
import { useTranslation } from "react-i18next";
import { certProblem, type CertProblem } from "./certProblem";
import { CopyButton } from "./ui/Copy";
import { Notice } from "./ui/Notice";

// shortText is the problem in a few words, lower case to follow a colon.
function shortText(t: TFunction, p: CertProblem): string {
  const s = t(`certificate.problem.short.${p.kind}`);
  const extra = p.kind === "notFound" ? [p.status, p.ip] : p.kind === "elsewhere" || p.kind === "connection" ? [p.ip] : [];
  const tail = extra.filter(Boolean).join(", ");
  return tail ? `${s} (${tail})` : s;
}

function capital(s: string): string {
  return s.charAt(0).toUpperCase() + s.slice(1);
}

/**
 * certErrorSummary is a stored certificate error in one short sentence, for
 * lists and the overview. domain names the site or parked domain where the
 * error itself does not.
 */
export function certErrorSummary(t: TFunction, raw: string, domain = ""): string {
  const p = certProblem(raw);
  if (!p.domain) p.domain = domain;
  return capital(shortText(t, p));
}

/**
 * CertErrorNotice shows a failed certificate attempt: what went wrong and
 * what to do in plain words, the raw message of Let's Encrypt folded away
 * with a copy button.
 */
export function CertErrorNotice({ error, domain = "", tone = "err", retry = true }: { error: string; domain?: string; tone?: "err" | "warn"; retry?: boolean }) {
  const { t } = useTranslation();
  const p = certProblem(error);
  if (!p.domain) p.domain = domain;
  const params = { domain: p.domain || domain, ip: p.ip || t("certificate.problem.someServer"), host: p.host };
  return (
    <Notice tone={tone} title={t("certificate.problem.title", { summary: shortText(t, p) })}>
      <div className="ui-stack-tight">
        <p className="ui-flush">
          {t(`certificate.problem.hint.${p.kind}`, params)}
          {p.more > 0 && <> {t("certificate.problem.more", { count: p.more })}</>}
          {retry && <> {t("certificate.problem.retry")}</>}
        </p>
        <details>
          <summary>{t("certificate.problem.raw")}</summary>
          <div className="ui-stack-tight">
            <pre className="ui-code ui-flush">{error}</pre>
            <span>
              <CopyButton text={error} label={t("certificate.problem.copy")} />
            </span>
          </div>
        </details>
      </div>
    </Notice>
  );
}
