// SPDX-License-Identifier: AGPL-3.0-or-later

import { ArrowLeft, Globe, PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { createContext, useCallback, useContext, useEffect, useState, type FormEvent } from "react";
import { Trans, useTranslation } from "react-i18next";
import { CertErrorNotice, certErrorSummary } from "./CertError";
import { CertificateCard } from "./Certificate";
import i18n from "./i18n";
import { ApiError } from "./api";
import { BulkSkip } from "./bulk";
import { parkedCertBase, renewCert } from "./certs";
import { deleteParked, listParked, parkedMessage, setParked, setParkedOwner, type ParkedDomain, type ParkedTLS } from "./parked";
import { listUsers, type Account } from "./users";
import { choiceName, defaultPageId, listPages, type StatusPage } from "./pages";
import { formatHash } from "./routes";
import { domainProblem, listSites, newSiteHash } from "./sites";
import {
  Badge,
  Button,
  Card,
  Field,
  IconButton,
  IconLink,
  ListBulk,
  Notice,
  PageHead,
  RelTime,
  RowActions,
  selectColumn,
  SelectToggle,
  Table,
  useSelectMode,
  type Column,
  type ListBulkAction,
  type Sort,
  type Tone,
} from "./ui";

type QueryProps = {
  /** The address query: q, page, sort, dir; new=1 or edit=<domain> for one view. */
  query?: URLSearchParams;
  /** Replaces the query in the address without a new history entry. */
  onQuery?: (q: URLSearchParams) => void;
  /** An agency sees its own parked domains only (ADR-0088 addendum 1). */
  agency?: boolean;
  /** An admin sees and sets the agency that owns a parked domain. */
  admin?: boolean;
  /** How many sites an agency may hold (ADR-0088): at its maximum it makes no site of a parked domain. */
  maxSites?: number;
};

// Whether an agency looks at the page: it cannot manage the parking pages.
const AgencyView = createContext(false);
// Whether an admin looks at the page: it hands parked domains to agencies.
const AdminView = createContext(false);

const parkedHash = (q?: Record<string, string>) => formatHash({ page: "parked", ...(q ? { query: new URLSearchParams(q) } : {}) });

type HTTPS = { tone: Tone; label: string; rank: number };

function httpsOf(t: ParkedTLS): HTTPS {
  if (!t.enabled) return { tone: "off", label: i18n.t("parked.https.off"), rank: 3 };
  if (t.active) return { tone: "ok", label: i18n.t("parked.https.on"), rank: 2 };
  return t.error
    ? { tone: "err", label: i18n.t("parked.https.failed"), rank: 0 }
    : { tone: "warn", label: i18n.t("parked.https.waiting"), rank: 1 };
}

// Parked lists the parked domains and parks new ones. A parked domain shows
// a parking page on every path; it is dropped when a site takes the domain.
export function Parked({ agency = false, admin = false, ...props }: QueryProps) {
  return (
    <AgencyView.Provider value={agency}>
      <AdminView.Provider value={admin}>
        <ParkedView {...props} />
      </AdminView.Provider>
    </AgencyView.Provider>
  );
}

function ParkedView({ query = new URLSearchParams(), onQuery = () => undefined, maxSites = 0 }: QueryProps) {
  const agency = useContext(AgencyView);
  const admin = useContext(AdminView);
  const { t } = useTranslation();
  const [parked, setList] = useState<ParkedDomain[] | null>(null);
  const [pages, setPages] = useState<StatusPage[]>([]);
  const [loadError, setLoadError] = useState("");
  const [done, setDone] = useState("");
  const [unparking, setUnparking] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  // An agency's list of sites holds exactly its own sites: their number
  // against its maximum says whether it may make a site of a parked domain.
  // Counted here, not taken from the login, as parking a site frees a place.
  const [held, setHeld] = useState<number | null>(null);
  const load = useCallback(async () => {
    try {
      const [list, all] = await Promise.all([listParked(), listPages()]);
      setList(list);
      setPages(all.filter((p) => p.kind === "parking"));
      setLoadError("");
    } catch (err) {
      setLoadError(parkedMessage(err));
    }
    if (agency) {
      // Without the count the link stays: the new-site page says why it is closed.
      listSites().then((s) => setHeld(s.length), () => setHeld(null));
    }
  }, [agency]);
  const canMakeSite = !agency || held === null || held < maxSites;

  useEffect(() => {
    void load();
  }, [load]);

  // A certificate comes in the background: look again while one is pending.
  const pending = parked?.some((p) => p.tls.enabled && !p.tls.active && !p.tls.error) ?? false;
  useEffect(() => {
    if (!pending) return;
    const t = setInterval(() => void load(), 10000);
    return () => clearInterval(t);
  }, [pending, load]);

  // Bulk actions (ADR-0100): the select boxes show after "Select".
  const mode = useSelectMode((parked ?? []).map((p) => p.domain));

  const set = (changes: Record<string, string>) => {
    const next = new URLSearchParams(query);
    for (const [k, v] of Object.entries(changes)) {
      if (v) next.set(k, v);
      else next.delete(k);
    }
    onQuery(next);
  };

  const changed = async (msg: string) => {
    setDone(msg);
    set({ new: "", edit: "" });
    await load();
  };

  const unpark = async (domain: string) => {
    setBusy(true);
    setError("");
    setDone("");
    try {
      await deleteParked(domain);
      setUnparking(null);
      await changed(t("parked.unpark.done", { domain }));
    } catch (err) {
      setError(parkedMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const listLink = (
    <a className="ui-btn" href={parkedHash()}>
      <ArrowLeft size={16} aria-hidden="true" />
      {t("parked.allLink")}
    </a>
  );

  if (!parked) {
    return (
      <>
        <PageHead title={t("parked.title")} />
        {loadError ? (
          <Notice tone="err" title={loadError}>
            <Button onClick={() => void load()}>{t("common.actions.tryAgain")}</Button>
          </Notice>
        ) : (
          <p aria-busy="true">{t("common.status.loading")}</p>
        )}
      </>
    );
  }

  const pageName = (id: string) => pages.find((p) => p.id === id)?.name ?? id;

  const unparkDialog = unparking && (
    <section className="ui-card ui-card-body ui-stack" role="alertdialog" aria-labelledby="unpark-title">
      <h2 id="unpark-title" className="ui-flush">
        {t("parked.unpark.title", { domain: unparking })}
      </h2>
      <p className="ui-flush">{t("parked.unpark.text")}</p>
      {error && <Notice tone="err" title={error} />}
      <div className="ui-row">
        <Button variant="danger" disabled={busy} onClick={() => void unpark(unparking)}>
          {t("parked.unpark.confirm", { domain: unparking })}
        </Button>
        <Button disabled={busy} onClick={() => setUnparking(null)}>
          {t("common.actions.cancel")}
        </Button>
      </div>
    </section>
  );

  if (query.get("new") === "1") {
    return (
      <>
        <PageHead title={t("parked.new.title")} description={t("parked.new.description")} actions={listLink} />
        <Card>
          <ParkForm pages={pages} onCancel={() => set({ new: "" })} onParked={changed} />
        </Card>
      </>
    );
  }

  const editDomain = query.get("edit");
  if (editDomain !== null) {
    const p = parked.find((x) => x.domain === editDomain);
    if (!p) {
      return (
        <>
          <PageHead title={t("parked.title")} actions={listLink} />
          <Notice tone="warn" title={t("parked.notParked", { domain: editDomain })} />
        </>
      );
    }
    return (
      <>
        <PageHead title={p.domain} description={<Trans i18nKey="parked.parkedSince" components={{ time: <RelTime iso={p.createdAt} /> }} />} actions={listLink} />
        <TLSNotice tls={p.tls} domain={p.domain} />
        <Card title={t("parked.edit.card")}>
          <EditForm key={p.domain + p.updatedAt} parked={p} pages={pages} onCancel={() => set({ edit: "" })} onSaved={changed} />
        </Card>
        {admin && (
          <Card title={t("parked.owner.card")}>
            <OwnerForm key={p.domain + p.updatedAt} parked={p} onSaved={changed} />
          </Card>
        )}
        <CertificateCard
          base={parkedCertBase(p.domain)}
          name={p.domain}
          tls={p.tls}
          offHint={t("parked.edit.certOffHint")}
          onChange={load}
        />
        <Card title={t("parked.edit.makeSite")}>
          <div className="ui-stack">
            <p className="ui-flush">{t("parked.edit.makeSiteText", { domain: p.domain })}</p>
            {canMakeSite ? (
              <div className="ui-row">
                <a className="ui-btn" href={newSiteHash(p.domain, p.tls.enabled)}>
                  {t("parked.edit.makeSite")}
                </a>
              </div>
            ) : (
              <Notice tone="warn" title={t("parked.edit.makeSiteFull", { domain: p.domain })} />
            )}
          </div>
        </Card>
        {unparkDialog || (
          <Card title={t("parked.edit.unpark")}>
            <div className="ui-stack">
              <p className="ui-flush">{t("parked.edit.unparkText", { domain: p.domain })}</p>
              <div className="ui-row">
                <Button variant="danger" onClick={() => setUnparking(p.domain)}>
                  {t("parked.unpark.confirm", { domain: p.domain })}
                </Button>
              </div>
            </div>
          </Card>
        )}
      </>
    );
  }

  const columns: Column<ParkedDomain>[] = [
    {
      key: "domain",
      header: t("parked.columns.domain"),
      sortValue: (p) => p.domain,
      cell: (p) => (
        <span className="ui-cell-main">
          <a href={parkedHash({ edit: p.domain })}>{p.domain}</a>
        </span>
      ),
    },
    ...(admin
      ? [
          {
            key: "owner",
            header: t("parked.columns.owner"),
            sortValue: (p: ParkedDomain) => p.owner ?? "",
            cell: (p: ParkedDomain) => p.owner ?? <span className="ui-muted">{t("parked.owner.serverShort")}</span>,
          },
        ]
      : []),
    { key: "page", header: t("parked.columns.page"), sortValue: (p) => pageName(p.page), cell: (p) => pageName(p.page) },
    {
      key: "https",
      header: t("parked.columns.https"),
      sortValue: (p) => httpsOf(p.tls).rank,
      cell: (p) => {
        const h = httpsOf(p.tls);
        return (
          <div className="ui-stack-tight">
            <span className="ui-row">
              <Badge tone={h.tone}>{h.label}</Badge>
            </span>
            {p.tls.active && p.tls.notAfter && (
              <p className="ui-hint ui-flush">
                <Trans i18nKey="parked.https.expires" components={{ time: <RelTime iso={p.tls.notAfter} /> }} />
              </p>
            )}
            {h.rank === 0 && p.tls.error && <p className="ui-hint ui-flush">{certErrorSummary(t, p.tls.error, p.domain)}</p>}
          </div>
        );
      },
    },
    { key: "created", header: t("parked.columns.created"), sortValue: (p) => p.createdAt, cell: (p) => <RelTime iso={p.createdAt} /> },
    {
      key: "actions",
      header: t("parked.columns.actions"),
      srHeader: true,
      cell: (p) => (
        <RowActions>
          <IconLink label={t("parked.actions.changeLabel", { domain: p.domain })} text={t("parked.actions.change")} icon={<PencilSimple size={16} />} href={parkedHash({ edit: p.domain })} />
          {canMakeSite && (
            <IconLink label={t("parked.actions.makeSiteLabel", { domain: p.domain })} text={t("parked.actions.makeSite")} icon={<Globe size={16} />} href={newSiteHash(p.domain, p.tls.enabled)} />
          )}
          <IconButton
            label={t("parked.actions.unparkLabel", { domain: p.domain })}
            text={t("parked.actions.unpark")} icon={<Trash size={16} />}
            danger
            disabled={busy}
            onClick={() => {
              setError("");
              setUnparking(p.domain);
            }}
          />
        </RowActions>
      ),
    },
  ];

  const q = (query.get("q") ?? "").trim().toLowerCase();
  const pageFilter = query.get("page") ?? "";
  const shown = parked.filter((p) => (!q || p.domain.includes(q)) && (!pageFilter || p.page === pageFilter));
  const sortKey = query.get("sort");
  const sort: Sort | undefined = sortKey ? { key: sortKey, dir: query.get("dir") === "desc" ? "desc" : "asc" } : undefined;
  const picked = parked.filter((p) => mode.sel.has(p.domain));
  const withSelect = mode.active ? [selectColumn(mode.sel, shown, (p) => p.domain, { all: t("parked.bulk.selectAll"), one: (p) => t("parked.bulk.selectOne", { name: p.domain }) }), ...columns] : columns;

  return (
    <>
      <PageHead
        title={t("parked.title")}
        description={t(agency ? "parked.agencyDescription" : "parked.description")}
        actions={
          <a className="ui-btn ui-btn-primary" href={parkedHash({ new: "1" })}>
            <Plus size={16} aria-hidden="true" />
            {t("parked.new.button")}
          </a>
        }
      />
      {loadError && <Notice tone="err" title={loadError} />}
      {done && <Notice tone="ok" title={done} />}
      {unparkDialog}
      <ListBulk
        label={t("parked.bulk.bar")}
        picked={picked}
        rowKey={(p) => p.domain}
        rowLabel={(p) => p.domain}
        actions={parkedActions(pages, admin)}
        errorText={parkedMessage}
        auditLink={admin}
        onClear={mode.sel.clear}
        onClose={mode.end}
        onFinished={() => void load()}
      />
      <Card padded={false}>
        <div className="ui-filters">
          <input
            className="ui-input"
            type="search"
            aria-label={t("parked.filter.label")}
            placeholder={t("parked.filter.placeholder")}
            value={query.get("q") ?? ""}
            onChange={(e) => set({ q: e.target.value })}
          />
          <select className="ui-select" aria-label={t("parked.filter.page")} value={pageFilter} onChange={(e) => set({ page: e.target.value })}>
            <option value="">{t("parked.filter.allPages")}</option>
            {pages.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
          {parked.length > 1 && <SelectToggle mode={mode} />}
        </div>
        <Table
          label={t("parked.table.label")}
          actionsBelow
          columns={withSelect}
          rows={shown}
          rowKey={(p) => p.domain}
          {...(sort ? { sort } : {})}
          onSort={(s) => set({ sort: s.key, dir: s.dir })}
          empty={parked.length === 0 ? t("parked.table.none") : t("parked.table.noMatch")}
        />
      </Card>
    </>
  );
}

/**
 * parkedActions are the bulk actions of the list of parked domains
 * (ADR-0100): status page, owner (admins), renew certificate and delete.
 * The owner is chosen by account id; the list names the owner by account
 * name, so the chooser keeps the names of the agencies it loaded.
 */
export function parkedActions(pages: readonly StatusPage[], admin: boolean): ListBulkAction<ParkedDomain>[] {
  const t = i18n.t.bind(i18n);
  const agencies = new Map<string, string>();
  const actions: ListBulkAction<ParkedDomain>[] = [
    {
      id: "page",
      label: t("parked.bulk.page"),
      title: (v) => t("parked.bulk.pageTitle", { page: pages.find((p) => p.id === v)?.name ?? v }),
      skip: (p, v) => (p.page === v ? t("parked.bulk.skip.samePage") : undefined),
      run: (p, v) => setParked(p.domain, v, p.tls.enabled),
      choose: { label: t("parked.form.page"), load: () => Promise.resolve(pages.map((p) => ({ value: p.id, label: choiceName(p) }))) },
    },
  ];
  if (admin) {
    actions.push({
      id: "owner",
      label: t("parked.bulk.owner"),
      title: (v) => (v === "0" ? t("parked.bulk.ownerServer") : t("parked.bulk.ownerTitle", { agency: agencies.get(v) ?? v })),
      skip: (p, v) => ((p.owner ?? "") === (v === "0" ? "" : agencies.get(v)) ? t("parked.bulk.skip.sameOwner") : undefined),
      run: (p, v) => setParkedOwner(p.domain, Number(v)),
      choose: {
        label: t("parked.owner.label"),
        hint: t("parked.owner.hint"),
        load: async () => {
          const list = (await listUsers()).filter((u: Account) => u.role === "agency");
          for (const u of list) agencies.set(String(u.id), u.username);
          return [{ value: "0", label: t("parked.owner.server") }, ...list.map((u) => ({ value: String(u.id), label: u.username }))];
        },
      },
    });
  }
  actions.push(
    {
      id: "renew",
      label: t("parked.bulk.renew"),
      skip: (p) => (p.tls.enabled ? undefined : t("parked.bulk.skip.noHTTPS")),
      run: async (p) => {
        try {
          await renewCert(parkedCertBase(p.domain));
        } catch (err) {
          if (err instanceof ApiError && err.code === "renew_too_soon") throw new BulkSkip(parkedMessage(err));
          throw err;
        }
      },
    },
    {
      id: "unpark",
      label: t("parked.bulk.unpark"),
      danger: true,
      run: (p) => deleteParked(p.domain),
      note: <p className="ui-hint ui-flush">{t("parked.unpark.text")}</p>,
      confirm: (count) => ({ phrase: t("parked.bulk.phrase", { count }), button: t("parked.bulk.unparkButton", { count }) }),
    },
  );
  return actions;
}

function TLSNotice({ tls, domain }: { tls: ParkedTLS; domain: string }) {
  const { t } = useTranslation();
  if (!tls.enabled || tls.active) return null;
  if (tls.error) {
    return (
      <CertErrorNotice error={tls.error} domain={domain} />
    );
  }
  return <Notice tone="warn" title={t("parked.tls.waiting")} />;
}

function PageSelect({ pages, value, onChange }: { pages: StatusPage[]; value: string; onChange: (v: string) => void }) {
  const { t } = useTranslation();
  const agency = useContext(AgencyView);
  return (
    <div className="ui-narrow">
      <Field label={t("parked.form.page")} hint={t(agency ? "parked.form.pageHintAgency" : "parked.form.pageHint")}>
        <select className="ui-select" value={value} onChange={(e) => onChange(e.target.value)}>
          {pages.map((p) => (
            <option key={p.id} value={p.id}>
              {choiceName(p)}
            </option>
          ))}
        </select>
      </Field>
    </div>
  );
}

function ParkForm({ pages, onParked, onCancel }: { pages: StatusPage[]; onParked: (msg: string) => Promise<void>; onCancel: () => void }) {
  const { t } = useTranslation();
  const [domain, setDomain] = useState("");
  const [page, setPage] = useState(() => defaultPageId(pages, "parking"));
  const [tls, setTls] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function submit(e: FormEvent) {
    e.preventDefault();
    const d = domain.trim().toLowerCase();
    const problem = d === "" ? t("parked.form.enterDomain") : domainProblem(d);
    if (problem) {
      setError(problem);
      return;
    }
    setBusy(true);
    setError("");
    try {
      const p = await setParked(d, page, tls);
      await onParked(
        p.tls.enabled && !p.tls.active
          ? t("parked.form.parkedHttp", { domain: p.domain })
          : t("parked.form.parked", { domain: p.domain }),
      );
    } catch (err) {
      setError(parkedMessage(err));
      setBusy(false);
    }
  }

  return (
    <form className="ui-stack" onSubmit={(e) => void submit(e)} noValidate aria-label={t("parked.form.label")}>
      <div className="ui-narrow">
        <Field label={t("parked.form.domain")} hint={t("parked.form.domainHint")}>
          <input className="ui-input" value={domain} onChange={(e) => setDomain(e.target.value)} autoComplete="off" spellCheck={false} />
        </Field>
      </div>
      <PageSelect pages={pages} value={page} onChange={setPage} />
      <label className="ui-check">
        <input type="checkbox" checked={tls} onChange={(e) => setTls(e.target.checked)} />
        {t("parked.form.https")}
      </label>
      {error && <Notice tone="err" title={error} />}
      <div className="ui-row">
        <Button type="submit" variant="primary" disabled={busy}>
          {busy ? t("parked.form.parking") : t("parked.form.submit")}
        </Button>
        <Button onClick={onCancel}>{t("common.actions.cancel")}</Button>
      </div>
    </form>
  );
}

// OwnerForm hands a parked domain to an agency or back to the server
// (ADR-0088 addendum 1); for admins.
function OwnerForm({ parked, onSaved }: { parked: ParkedDomain; onSaved: (msg: string) => Promise<void> }) {
  const { t } = useTranslation();
  const [agencies, setAgencies] = useState<Account[] | null>(null);
  const [owner, setOwner] = useState("0");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    listUsers()
      .then((all) => {
        const list = all.filter((u) => u.role === "agency");
        setAgencies(list);
        setOwner(String(list.find((u) => u.username === parked.owner)?.id ?? 0));
      })
      .catch((err) => setError(parkedMessage(err)));
  }, [parked.owner]);

  const current = String(agencies?.find((u) => u.username === parked.owner)?.id ?? 0);

  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const id = Number(owner);
      await setParkedOwner(parked.domain, id);
      const name = agencies?.find((u) => u.id === id)?.username;
      await onSaved(name ? t("parked.owner.savedAgency", { domain: parked.domain, agency: name }) : t("parked.owner.savedServer", { domain: parked.domain }));
    } catch (err) {
      setError(parkedMessage(err));
      setBusy(false);
    }
  }

  if (agencies === null) return error ? <Notice tone="err" title={error} /> : <p aria-busy="true">{t("common.status.loading")}</p>;

  return (
    <form className="ui-stack" onSubmit={(e) => void save(e)} noValidate aria-label={t("parked.owner.card")}>
      <div className="ui-narrow">
        <Field label={t("parked.owner.label")} hint={agencies.length === 0 ? t("parked.owner.noAgencies") : t("parked.owner.hint")}>
          <select className="ui-select" value={owner} onChange={(e) => setOwner(e.target.value)}>
            <option value="0">{t("parked.owner.server")}</option>
            {agencies.map((u) => (
              <option key={u.id} value={String(u.id)}>
                {u.username}
              </option>
            ))}
          </select>
        </Field>
      </div>
      {error && <Notice tone="err" title={error} />}
      <div className="ui-row">
        <Button type="submit" variant="primary" disabled={busy || owner === current}>
          {t("common.actions.save")}
        </Button>
      </div>
    </form>
  );
}

type EditProps = { parked: ParkedDomain; pages: StatusPage[]; onSaved: (msg: string) => Promise<void>; onCancel: () => void };

function EditForm({ parked, pages, onSaved, onCancel }: EditProps) {
  const { t } = useTranslation();
  const [page, setPage] = useState(parked.page);
  const [tls, setTls] = useState(parked.tls.enabled);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await setParked(parked.domain, page, tls);
      await onSaved(t("parked.form.saved", { domain: parked.domain }));
    } catch (err) {
      setError(parkedMessage(err));
      setBusy(false);
    }
  }

  return (
    <form className="ui-stack" onSubmit={(e) => void save(e)} noValidate>
      <PageSelect pages={pages} value={page} onChange={setPage} />
      <label className="ui-check">
        <input type="checkbox" checked={tls} onChange={(e) => setTls(e.target.checked)} />
        {t("parked.form.https")}
      </label>
      {error && <Notice tone="err" title={error} />}
      <div className="ui-row">
        <Button type="submit" variant="primary" disabled={busy || (page === parked.page && tls === parked.tls.enabled)}>
          {t("common.actions.save")}
        </Button>
        <Button disabled={busy} onClick={onCancel}>
          {t("common.actions.cancel")}
        </Button>
      </div>
    </form>
  );
}
