// SPDX-License-Identifier: AGPL-3.0-or-later

import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Trans, useTranslation } from "react-i18next";
import type { Site } from "./sites";
import {
  addSenderDomain,
  checkSiteMailDNS,
  dnsDomains,
  getSiteMail,
  getSiteMailLog,
  removeSenderDomain,
  setSiteMail,
  siteMailMessage,
  type DNSCheck,
  type SenderDomain,
  type SiteMail,
  type SiteMailChange,
  type SiteMailLogEntry,
  verifySenderDomain,
} from "./sitemail";
import {
  AppliesAtOnce,
  Badge,
  Button,
  Card,
  CopyButton,
  CopyValue,
  Field,
  Notice,
  RelTime,
  RowActions,
  Switch,
  Table,
  type Tone,
} from "./ui";

type Props = {
  site: Site;
  /** Admins pause a site's mail and change its limits (ADR-0097). */
  admin: boolean;
};

const statusTone: Record<DNSCheck["status"], Tone> = {
  ok: "ok",
  missing: "warn",
  wrong: "err",
  unknown: "off",
};
const resultTone: Record<SiteMailLogEntry["result"], Tone> = {
  sent: "ok",
  refused: "err",
  limited: "warn",
  failed: "warn",
};

// SiteMailCard turns PHP's mail() on for a site and shows what the site's
// domain needs in DNS (ADR-0097). Missing records only warn: some
// customers keep their DNS themselves, so everyone who sees the site sees
// the records with a copy button.
export function SiteMailCard({ site, admin }: Props) {
  const { t } = useTranslation();
  const [mail, setMail] = useState<SiteMail | null>(null);
  const [dns, setDNS] = useState<DNSCheck[] | null>(null);
  const [dnsDomain, setDNSDomain] = useState("");
  const [log, setLog] = useState<SiteMailLogEntry[]>([]);
  const [local, setLocal] = useState("");
  const [domain, setDomain] = useState("");
  const [perHour, setPerHour] = useState("");
  const [perDay, setPerDay] = useState("");
  const [busy, setBusy] = useState(false);
  const [checking, setChecking] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  const [newDomain, setNewDomain] = useState("");
  const [removing, setRemoving] = useState("");

  const show = useCallback((m: SiteMail) => {
    setMail(m);
    const [l = "", d = ""] = m.sender.split("@");
    setLocal(l);
    setDomain(d);
    setPerHour(String(m.perHour));
    setPerDay(String(m.perDay));
  }, []);

  const checkDNS = useCallback(
    (domain = "") => {
      setChecking(true);
      checkSiteMailDNS(site.name, domain)
        .then((r) => {
          setDNS(r.records);
          setDNSDomain(r.domain);
        })
        .catch((err: unknown) => setError(siteMailMessage(err)))
        .finally(() => setChecking(false));
    },
    [site.name],
  );

  useEffect(() => {
    getSiteMail(site.name)
      .then((m) => {
        show(m);
        if (m.enabled) {
          checkDNS();
          getSiteMailLog(site.name, 10)
            .then(setLog)
            .catch(() => setLog([]));
        }
      })
      .catch((err: unknown) => setError(siteMailMessage(err)));
  }, [site.name, show, checkDNS]);

  const change = async (c: SiteMailChange, message: string) => {
    setBusy(true);
    setError("");
    setDone("");
    try {
      const m = await setSiteMail(site.name, c);
      show(m);
      setDone(message);
      if (m.enabled) checkDNS();
    } catch (err) {
      setError(siteMailMessage(err));
    } finally {
      setBusy(false);
    }
  };

  // run calls a sender domain route and shows the answer.
  const run = async (call: () => Promise<SiteMail>, message: string) => {
    setBusy(true);
    setError("");
    setDone("");
    try {
      show(await call());
      setDone(message);
      return true;
    } catch (err) {
      setError(siteMailMessage(err));
      return false;
    } finally {
      setBusy(false);
    }
  };

  const addDomain = async (e: FormEvent) => {
    e.preventDefault();
    const d = newDomain.trim().toLowerCase();
    if (
      await run(
        () => addSenderDomain(site.name, d),
        t("siteMail.domainAdded", { domain: d }),
      )
    )
      setNewDomain("");
  };

  const saveSender = (e: FormEvent) => {
    e.preventDefault();
    void change(
      { sender: local.trim() + "@" + domain },
      t("siteMail.senderSaved"),
    );
  };

  const saveLimits = (e: FormEvent) => {
    e.preventDefault();
    void change(
      { perHour: Number(perHour), perDay: Number(perDay) },
      t("siteMail.limitsSaved"),
    );
  };

  if (mail === null) {
    return (
      <Card title={t("siteMail.title")}>
        {error ? (
          <Notice tone="err" title={error} />
        ) : (
          <p className="ui-hint" aria-busy="true">
            {t("siteMail.loading")}
          </p>
        )}
      </Card>
    );
  }

  const engine = mail.engine;
  const blocking = dns?.some((c) => c.blocking) ?? false;

  return (
    <Card title={t("siteMail.title")} actions={<AppliesAtOnce />}>
      <div className="ui-stack">
        <p className="ui-hint">
          <Trans i18nKey="siteMail.intro" components={{ code: <code /> }} />
        </p>
        <Switch
          checked={mail.enabled}
          disabled={busy}
          onChange={(next) =>
            void change(
              { enabled: next },
              t(next ? "siteMail.turnedOn" : "siteMail.turnedOff"),
            )
          }
          hint={t("siteMail.switchHint", {
            perHour: mail.perHour,
            perDay: mail.perDay,
          })}
        >
          {t("siteMail.switch")}
        </Switch>

        {mail.paused && <Notice tone="warn" title={t("siteMail.paused")} />}
        {mail.enabled && engine.state === "installing" && (
          <Notice tone="info" title={t("siteMail.installing")} />
        )}
        {engine.state === "failed" && (
          <Notice tone="err" title={t("siteMail.installFailed")}>
            {engine.error}
          </Notice>
        )}
        {mail.enabled && engine.state === "on" && !engine.running && (
          <Notice tone="err" title={t("siteMail.notRunning")} />
        )}
        {engine.state !== "" && !engine.firewall && (
          <Notice tone="warn" title={t("siteMail.noFirewall")} />
        )}
        {error && <Notice tone="err" title={error} />}
        {done && <Notice tone="ok" title={done} />}

        {mail.enabled && (
          <p>
            {t("siteMail.sent", {
              hour: mail.sentHour,
              perHour: mail.perHour,
              day: mail.sentDay,
              perDay: mail.perDay,
            })}
          </p>
        )}

        <form className="ui-stack" onSubmit={saveSender}>
          <div className="ui-field">
            <label htmlFor={`mail-sender-${site.name}`}>
              {t("siteMail.sender")}
            </label>
            <div className="ui-row ui-mail-sender">
              <input
                id={`mail-sender-${site.name}`}
                className="ui-input"
                value={local}
                onChange={(e) => setLocal(e.target.value)}
                disabled={busy}
                autoComplete="off"
                aria-describedby={`mail-sender-hint-${site.name}`}
              />
              <span aria-hidden="true">@</span>
              <select
                className="ui-select"
                value={domain}
                onChange={(e) => setDomain(e.target.value)}
                disabled={busy}
                aria-label={t("siteMail.senderDomain")}
              >
                {mail.domains.map((d) => (
                  <option key={d} value={d}>
                    {d}
                  </option>
                ))}
              </select>
            </div>
            <p className="ui-hint" id={`mail-sender-hint-${site.name}`}>
              {t("siteMail.senderHint")}
            </p>
          </div>
          <div>
            <Button
              type="submit"
              disabled={busy || local.trim() + "@" + domain === mail.sender}
            >
              {t("siteMail.saveSender")}
            </Button>
          </div>
        </form>

        {mail.enabled && (
          <section
            className="ui-stack"
            aria-labelledby={`mail-domains-${site.name}`}
          >
            <h3 id={`mail-domains-${site.name}`}>
              {t("siteMail.domainsTitle")}
            </h3>
            <p className="ui-hint">{t("siteMail.domainsIntro")}</p>
            {mail.senderDomains.length > 0 && (
              <Table
                label={t("siteMail.domainsTitle")}
                rowKey={(d) => d.domain}
                rows={mail.senderDomains}
                columns={[
                  {
                    key: "domain",
                    header: t("siteMail.domain"),
                    cell: (d) => d.domain,
                    main: true,
                  },
                  {
                    key: "record",
                    header: t("siteMail.dkimRecord"),
                    cell: (d) => (
                      <div className="ui-stack ui-stack-tight">
                        <CopyValue
                          icon
                          value={d.record.name}
                          label={t("siteMail.copyName")}
                        />
                        <span className="ui-copy">
                          <code title={d.record.value}>
                            {shortValue(d.record.value)}
                          </code>
                          <CopyButton
                            icon
                            text={d.record.value}
                            label={t("siteMail.copyValue")}
                          />
                        </span>
                      </div>
                    ),
                  },
                  {
                    key: "status",
                    header: t("siteMail.status"),
                    cell: (d) => (
                      <Badge tone={d.verified ? "ok" : "warn"}>
                        {t(
                          d.verified
                            ? "siteMail.domainVerified"
                            : "siteMail.domainWaiting",
                        )}
                      </Badge>
                    ),
                  },
                  {
                    key: "actions",
                    header: "",
                    cell: (d) => (
                      <DomainActions
                        d={d}
                        busy={busy}
                        onVerify={() =>
                          void run(
                            () => verifySenderDomain(site.name, d.domain),
                            t("siteMail.domainVerifiedNow", {
                              domain: d.domain,
                            }),
                          )
                        }
                        onRemove={() => setRemoving(d.domain)}
                      />
                    ),
                  },
                ]}
              />
            )}
            {removing && (
              <Notice
                tone="warn"
                title={t("siteMail.removeTitle", { domain: removing })}
              >
                <p>{t("siteMail.removeText")}</p>
                <div className="ui-row">
                  <Button
                    variant="danger"
                    disabled={busy}
                    onClick={() => {
                      const d = removing;
                      setRemoving("");
                      void run(
                        () => removeSenderDomain(site.name, d),
                        t("siteMail.domainRemoved", { domain: d }),
                      );
                    }}
                  >
                    {t("siteMail.remove")}
                  </Button>
                  <Button
                    variant="secondary"
                    disabled={busy}
                    onClick={() => setRemoving("")}
                  >
                    {t("siteMail.cancel")}
                  </Button>
                </div>
              </Notice>
            )}
            <form
              className="ui-row ui-row-field"
              onSubmit={(e) => void addDomain(e)}
            >
              <Field label={t("siteMail.newDomain")}>
                <input
                  className="ui-input"
                  value={newDomain}
                  onChange={(e) => setNewDomain(e.target.value)}
                  disabled={busy}
                  placeholder="example.org"
                  autoComplete="off"
                />
              </Field>
              <Button
                type="submit"
                variant="secondary"
                disabled={busy || newDomain.trim() === ""}
              >
                {t("siteMail.addDomain")}
              </Button>
            </form>
          </section>
        )}

        {admin && (
          <form className="ui-stack" onSubmit={saveLimits}>
            <h3>{t("siteMail.adminTitle")}</h3>
            <Switch
              checked={mail.paused}
              disabled={busy}
              onChange={(next) =>
                void change(
                  { paused: next },
                  t(next ? "siteMail.pausedNow" : "siteMail.resumed"),
                )
              }
              hint={t("siteMail.pauseHint")}
            >
              {t("siteMail.pause")}
            </Switch>
            <h4>{t("siteMail.limitsTitle")}</h4>
            <p className="ui-hint">{t("siteMail.limitsIntro")}</p>
            <div className="ui-row ui-row-field">
              <Field
                label={t("siteMail.perHour")}
                hint={t("siteMail.perHourHint")}
              >
                <input
                  className="ui-input ui-input-num"
                  type="number"
                  min={1}
                  max={10000}
                  value={perHour}
                  onChange={(e) => setPerHour(e.target.value)}
                  disabled={busy}
                />
              </Field>
              <Field
                label={t("siteMail.perDay")}
                hint={t("siteMail.perDayHint")}
              >
                <input
                  className="ui-input ui-input-num"
                  type="number"
                  min={1}
                  max={100000}
                  value={perDay}
                  onChange={(e) => setPerDay(e.target.value)}
                  disabled={busy}
                />
              </Field>
            </div>
            <div>
              <Button
                type="submit"
                disabled={
                  busy ||
                  (perHour === String(mail.perHour) &&
                    perDay === String(mail.perDay))
                }
              >
                {t("siteMail.saveLimits")}
              </Button>
            </div>
          </form>
        )}

        {mail.enabled && (
          <section
            className="ui-stack"
            aria-labelledby={`mail-dns-${site.name}`}
          >
            <h3 id={`mail-dns-${site.name}`}>{t("siteMail.dnsTitle")}</h3>
            <p className="ui-hint">{t("siteMail.dnsIntro")}</p>
            {dnsDomains(mail.domains).length > 1 && (
              <Field label={t("siteMail.dnsDomain")}>
                <select
                  className="ui-select"
                  value={dnsDomain}
                  disabled={checking}
                  onChange={(e) => checkDNS(e.target.value)}
                >
                  {dnsDomains(mail.domains).map((d) => (
                    <option key={d} value={d}>
                      {d}
                    </option>
                  ))}
                </select>
              </Field>
            )}
            {blocking && <Notice tone="err" title={t("siteMail.blocking")} />}
            {dns && (
              <Table
                label={t("siteMail.dnsTitle")}
                rowKey={(c) => c.kind + c.name}
                rows={dns}
                columns={[
                  {
                    key: "kind",
                    header: t("siteMail.kind"),
                    cell: (c) => t(`siteMail.kinds.${c.kind}`),
                    main: true,
                  },
                  {
                    key: "name",
                    header: t("siteMail.name"),
                    cell: (c) => (
                      <CopyValue
                        icon
                        value={c.name}
                        label={t("siteMail.copyName")}
                      />
                    ),
                  },
                  {
                    key: "want",
                    header: t("siteMail.value"),
                    cell: (c) => (
                      <CopyValue
                        icon
                        value={c.want}
                        label={t("siteMail.copyValue")}
                      />
                    ),
                  },
                  {
                    key: "status",
                    header: t("siteMail.status"),
                    cell: (c) => (
                      <Badge tone={c.blocking ? "err" : statusTone[c.status]}>
                        {t(`siteMail.states.${c.status}`)}
                      </Badge>
                    ),
                  },
                ]}
              />
            )}
            <div>
              <Button
                variant="secondary"
                disabled={checking}
                onClick={() => checkDNS(dnsDomain)}
              >
                {checking ? t("siteMail.checking") : t("siteMail.checkAgain")}
              </Button>
            </div>
          </section>
        )}

        {mail.enabled && log.length > 0 && (
          <section
            className="ui-stack"
            aria-labelledby={`mail-log-${site.name}`}
          >
            <h3 id={`mail-log-${site.name}`}>{t("siteMail.logTitle")}</h3>
            <Table
              label={t("siteMail.logTitle")}
              compact
              rowKey={(e) => String(e.id)}
              rows={log}
              columns={[
                {
                  key: "at",
                  header: t("siteMail.at"),
                  cell: (e) => <RelTime iso={e.at} />,
                  main: true,
                },
                {
                  key: "to",
                  header: t("siteMail.to"),
                  cell: (e) => e.recipients,
                },
                {
                  key: "result",
                  header: t("siteMail.result"),
                  cell: (e) => (
                    <Badge tone={resultTone[e.result]}>
                      {t(`siteMail.results.${e.result}`)}
                    </Badge>
                  ),
                },
                {
                  key: "reason",
                  header: t("siteMail.reason"),
                  cell: (e) => e.reason ?? "",
                },
              ]}
            />
          </section>
        )}
      </div>
    </Card>
  );
}

function DomainActions({
  d,
  busy,
  onVerify,
  onRemove,
}: {
  d: SenderDomain;
  busy: boolean;
  onVerify: () => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation();
  return (
    <RowActions>
      {!d.verified && (
        <Button variant="secondary" disabled={busy} onClick={onVerify}>
          {t("siteMail.verify")}
        </Button>
      )}
      <Button variant="danger" disabled={busy} onClick={onRemove}>
        {t("siteMail.remove")}
      </Button>
    </RowActions>
  );
}

// shortValue shortens a DKIM record for a list; the copy button copies all
// of it.
function shortValue(v: string): string {
  return v.length > 40 ? v.slice(0, 32) + "…" + v.slice(-6) : v;
}
