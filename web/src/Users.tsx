// SPDX-License-Identifier: AGPL-3.0-or-later

import { ArrowLeft, GearSix, PaperPlaneTilt, Plus } from "@phosphor-icons/react";
import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { Trans, useTranslation } from "react-i18next";
import { ApiError } from "./api";
import i18n from "./i18n";
import { formatHash } from "./routes";
import { SitePicker } from "./SitePicker";
import { listParked, type ParkedDomain } from "./parked";
import { listSites } from "./sites";
import { Badge, Button, Card, Field, IconLink, ListBulk, Notice, PageHead, RelTime, RowActions, selectColumn, SelectToggle, Table, useSelectMode, type Column, type ListBulkAction, type Sort } from "./ui";
import {
  createUser,
  deleteUser,
  getGrants,
  getOwnedParked,
  getUserPolicy,
  hasSecondFactor,
  isGrantee,
  inviteLink,
  listUsers,
  renewInvitation,
  resetUser,
  reachesAll,
  roleHint,
  roleName,
  roles,
  setGrants,
  setOwnedParked,
  setUserPolicy,
  updateUser,
  usersMessage,
  type Account,
  type Invitation,
  type Role,
  type UserPolicy,
} from "./users";

type QueryProps = {
  /** The address query: q, role, site, sort, dir; new=1 or user=<name> for one view. */
  query?: URLSearchParams;
  /** Replaces the query in the address without a new history entry. */
  onQuery?: (q: URLSearchParams) => void;
};

const usersHash = (q?: Record<string, string>) => formatHash({ page: "users", ...(q ? { query: new URLSearchParams(q) } : {}) });

// StatusBadges says in a few words whether an account can log in and how
// well it is protected.
function StatusBadges({ a }: { a: Account }) {
  const { t } = useTranslation();
  return (
    <span className="ui-row">
      {a.disabled && <Badge tone="err">{t("users.status.disabled")}</Badge>}
      {a.invited ? (
        a.invitationExpiresAt ? (
          <Badge tone="off">{t("users.status.invited")}</Badge>
        ) : (
          <Badge tone="warn">{t("users.status.invitationExpired")}</Badge>
        )
      ) : hasSecondFactor(a) ? (
        <Badge tone="ok">{t("users.status.secondFactorOn")}</Badge>
      ) : (
        <Badge tone="warn">{t("users.status.noSecondFactor")}</Badge>
      )}
    </span>
  );
}

// EmailLine names an account's address; one that waits for confirmation,
// such as the address an invitation went to, says so.
function EmailLine({ a }: { a: Account }) {
  const { t } = useTranslation();
  if (a.email) return <span>{a.email}</span>;
  if (a.unconfirmedEmail) {
    return (
      <span>
        {a.unconfirmedEmail} <span className="ui-hint">{t("users.list.unconfirmed")}</span>
      </span>
    );
  }
  return <span className="ui-hint">{t("users.list.noEmail")}</span>;
}

function LastLogin({ a }: { a: Account }) {
  const { t } = useTranslation();
  return a.lastLoginAt ? <RelTime iso={a.lastLoginAt} /> : <span className="ui-hint">{t("users.list.never")}</span>;
}

// SiteAccess says in the list which sites an account reaches: every site
// for admins and managers, the granted ones for users and agencies. Long
// lists end in a link to the account, where all of them are.
const shownSites = 3;

function SiteAccess({ a, total }: { a: Account; total: number }) {
  const { t } = useTranslation();
  if (reachesAll(a.role)) return <span className="ui-hint">{t("users.list.allSites", { count: total })}</span>;
  const s = a.sites ?? [];
  if (s.length === 0) return <span className="ui-hint">{t("users.list.noSites")}</span>;
  const more = s.length - shownSites;
  const listed = s.slice(0, more > 0 ? shownSites : s.length);
  return (
    <span>
      {listed.map((name, i) => (
        <span key={name}>
          <a href={formatHash({ page: "sites", site: { name } })}>{name}</a>
          {i < listed.length - 1 || more > 0 ? ", " : ""}
        </span>
      ))}
      {more > 0 && <a href={usersHash({ user: a.username })}>{t("users.list.moreSites", { count: more })}</a>}
    </span>
  );
}

// Users lists the panel accounts for admins (ADR-0035): new accounts get a
// one-time invitation link, users get the sites they may work on.
export function Users({ me, query = new URLSearchParams(), onQuery = () => undefined }: { me: string } & QueryProps) {
  const { t } = useTranslation();
  const [users, setUsers] = useState<Account[] | null>(null);
  const [policy, setPolicy] = useState<UserPolicy>({ requireSecondFactor: false });
  const [sites, setSites] = useState<string[]>([]);
  const [parked, setParked] = useState<ParkedDomain[]>([]);
  const [link, setLink] = useState<{ username: string; invitation: Invitation } | null>(null);
  const [done, setDone] = useState("");
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      // The parked domains only fill the pickers for agencies; without them
      // the rest of the page still works.
      const [list, all, p, pd] = await Promise.all([listUsers(), listSites(), getUserPolicy(), listParked().catch(() => [] as ParkedDomain[])]);
      setUsers(list);
      setPolicy(p);
      setSites(all.map((s) => s.name));
      setParked(pd);
      setError("");
    } catch (err) {
      setError(usersMessage(err));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  // Bulk actions (ADR-0100): the select boxes show after "Select".
  const mode = useSelectMode((users ?? []).map((u) => String(u.id)));

  const set = (changes: Record<string, string>) => {
    const next = new URLSearchParams(query);
    for (const [k, v] of Object.entries(changes)) {
      if (v) next.set(k, v);
      else next.delete(k);
    }
    onQuery(next);
  };

  const listLink = (
    <a className="ui-btn" href={usersHash()}>
      <ArrowLeft size={16} aria-hidden="true" />
      {t("users.allUsers")}
    </a>
  );

  if (!users) {
    return (
      <>
        <PageHead title={t("users.title")} />
        {error ? (
          <Notice tone="err" title={error}>
            <Button onClick={() => void load()}>{t("common.actions.tryAgain")}</Button>
          </Notice>
        ) : (
          <p aria-busy="true">{t("users.loading")}</p>
        )}
      </>
    );
  }

  // A new link replaces the view, so that it is the one thing on the page.
  const showLink = (username: string, invitation: Invitation) => {
    setDone("");
    setLink({ username, invitation });
    set({ new: "", user: "" });
  };

  if (query.get("new") === "1") {
    return (
      <>
        <PageHead title={t("users.invite.title")} description={t("users.invite.description")} actions={listLink} />
        <Card>
          <CreateForm
            sites={sites}
            parked={parkedOf(parked, "")}
            onCancel={() => set({ new: "" })}
            onCreated={(u, inv) => {
              showLink(u, inv);
              void load();
            }}
          />
        </Card>
      </>
    );
  }

  const name = query.get("user");
  if (name !== null) {
    const account = users.find((u) => u.username === name);
    if (!account) {
      return (
        <>
          <PageHead title={t("users.title")} actions={listLink} />
          <Notice tone="warn" title={t("users.noSuchAccount", { name })} />
        </>
      );
    }
    return (
      <AccountView
        key={account.id}
        account={account}
        policy={policy}
        self={account.username === me}
        sites={sites}
        parked={parked}
        back={listLink}
        onChange={load}
        onLink={showLink}
        onDeleted={async (msg) => {
          setLink(null);
          setDone(msg);
          set({ user: "" });
          await load();
        }}
      />
    );
  }

  const columns: Column<Account>[] = [
    {
      key: "username",
      header: t("users.list.user"),
      sortValue: (a) => a.username,
      cell: (a) => (
        <div className="ui-cell-main">
          <span className="ui-row ui-nowrap">
            {a.username === me ? <strong>{a.username}</strong> : <a href={usersHash({ user: a.username })}>{a.username}</a>}
            {a.username === me && <Badge tone="off">{t("users.list.you")}</Badge>}
          </span>
          {(a.email || a.unconfirmedEmail) && (
            <p className="ui-hint ui-flush">
              <EmailLine a={a} />
            </p>
          )}
        </div>
      ),
    },
    {
      key: "role",
      header: t("users.list.role"),
      sortValue: (a) => roles.indexOf(a.role),
      cell: (a) => roleName(a.role),
    },
    {
      key: "sites",
      header: t("users.list.sites"),
      sortValue: (a) => (reachesAll(a.role) ? Number.MAX_SAFE_INTEGER : (a.sites?.length ?? 0)),
      cell: (a) => <SiteAccess a={a} total={sites.length} />,
    },
    {
      key: "status",
      header: t("users.list.status"),
      sortValue: (a) => (a.disabled ? 0 : a.invited ? 1 : a.totpEnabled || a.passkeys > 0 ? 3 : 2),
      cell: (a) => (
        <div className="ui-cell-main">
          <StatusBadges a={a} />
          {a.invited && a.invitationExpiresAt && (
            <p className="ui-hint ui-flush">
              <Trans i18nKey="users.status.linkExpires" components={{ time: <RelTime iso={a.invitationExpiresAt} /> }} />
            </p>
          )}
        </div>
      ),
    },
    {
      key: "lastLogin",
      header: t("users.list.lastLogin"),
      sortValue: (a) => (a.lastLoginAt ? Date.parse(a.lastLoginAt) : 0),
      cell: (a) => <LastLogin a={a} />,
    },
    {
      key: "actions",
      header: t("users.list.actions"),
      srHeader: true,
      cell: (a) =>
        a.username === me ? null : (
          <RowActions>
            {a.invited && !a.invitationExpiresAt && (
              <IconLink
                label={t("users.list.inviteAgainUser", { name: a.username })}
                icon={<PaperPlaneTilt size={16} />}
                href={usersHash({ user: a.username })}
              />
            )}
            <IconLink label={t("users.list.manageUser", { name: a.username })} text={t("users.list.manage")} icon={<GearSix size={16} />} href={usersHash({ user: a.username })} />
          </RowActions>
        ),
    },
  ];

  const q = (query.get("q") ?? "").trim().toLowerCase();
  const role = query.get("role") ?? "";
  const site = query.get("site") ?? "";
  const reaches = (u: Account) => !site || reachesAll(u.role) || (u.sites ?? []).includes(site);
  const shown = users.filter((u) => (!q || u.username.includes(q)) && (!role || u.role === role) && reaches(u));
  const sortKey = query.get("sort");
  const sort: Sort | undefined = sortKey ? { key: sortKey, dir: query.get("dir") === "desc" ? "desc" : "asc" } : undefined;
  const picked = users.filter((u) => mode.sel.has(String(u.id)));
  const withSelect = mode.active ? [selectColumn(mode.sel, shown, (a) => String(a.id), { all: t("users.bulk.selectAll"), one: (a) => t("users.bulk.selectOne", { name: a.username }) }), ...columns] : columns;

  return (
    <>
      <PageHead
        title={t("users.title")}
        description={t("users.description")}
        actions={
          <a className="ui-btn ui-btn-primary" href={usersHash({ new: "1" })}>
            <Plus size={16} aria-hidden="true" />
            {t("users.invite.button")}
          </a>
        }
      />
      {error && <Notice tone="err" title={error} />}
      {done && <Notice tone="ok" title={done} />}
      {link && <LinkCard username={link.username} invitation={link.invitation} onClose={() => setLink(null)} />}
      <ListBulk
        label={t("users.bulk.bar")}
        picked={picked}
        rowKey={(a) => String(a.id)}
        rowLabel={(a) => a.username}
        actions={userActions(me)}
        errorText={bulkUsersError}
        auditLink
        onClear={mode.sel.clear}
        onClose={mode.end}
        onFinished={() => void load()}
      />
      <Card padded={false}>
        <div className="ui-filters">
          <input
            className="ui-input"
            type="search"
            aria-label={t("users.list.filter")}
            placeholder={t("users.list.filterPlaceholder")}
            value={query.get("q") ?? ""}
            onChange={(e) => set({ q: e.target.value })}
          />
          <select className="ui-select" aria-label={t("users.list.role")} value={role} onChange={(e) => set({ role: e.target.value })}>
            <option value="">{t("users.list.allRoles")}</option>
            {roles.map((r) => (
              <option key={r} value={r}>
                {roleName(r)}
              </option>
            ))}
          </select>
          {sites.length > 0 && (
            <select className="ui-select" aria-label={t("users.list.siteFilter")} value={site} onChange={(e) => set({ site: e.target.value })}>
              <option value="">{t("users.list.anySite")}</option>
              {sites.map((s) => (
                <option key={s} value={s}>
                  {t("users.list.reaches", { site: s })}
                </option>
              ))}
            </select>
          )}
          {users.length > 1 && <SelectToggle mode={mode} />}
        </div>
        <Table
          label={t("users.title")}
          columns={withSelect}
          rows={shown}
          rowKey={(a) => String(a.id)}
          {...(sort ? { sort } : {})}
          onSort={(s) => set({ sort: s.key, dir: s.dir })}
          empty={t("users.list.empty")}
        />
      </Card>
      <PolicyCard users={users} policy={policy} onChange={setPolicy} />
    </>
  );
}

/** bulkUsersError is the text of a failed account: the API's error, or a plain error of the bulk action. */
const bulkUsersError = (err: unknown) => (err instanceof Error && !(err instanceof ApiError) && !(err instanceof TypeError) ? err.message : usersMessage(err));

/** inviteAddress is the address an open invitation went to: a new link goes there again. */
const inviteAddress = (a: Account) => a.unconfirmedEmail || a.email;

/**
 * userActions are the bulk actions of the list of accounts (ADR-0100). The
 * own account is always left out, as on its own page. "Invite again" only
 * mails a new link to the address of the invitation: a link that is only
 * shown would be lost in a bulk run.
 */
export function userActions(me: string): ListBulkAction<Account>[] {
  const t = i18n.t.bind(i18n);
  const self = (a: Account) => (a.username === me ? t("users.bulk.skip.self") : undefined);
  return [
    {
      id: "invite",
      label: t("users.bulk.invite"),
      skip: (a) => self(a) ?? (!a.invited ? t("users.bulk.skip.notInvited") : inviteAddress(a) === "" ? t("users.bulk.skip.noAddress") : undefined),
      run: async (a) => {
        const inv = await renewInvitation(a.id, inviteAddress(a));
        if (!inv.emailedTo) throw new Error(t("users.bulk.notEmailed"));
      },
      note: <p className="ui-hint ui-flush">{t("users.bulk.inviteNote")}</p>,
    },
    { id: "disable", label: t("users.bulk.disable"), skip: (a) => self(a) ?? (a.disabled ? t("users.bulk.skip.disabled") : undefined), run: (a) => updateUser(a.id, { disabled: true }) },
    { id: "enable", label: t("users.bulk.enable"), skip: (a) => self(a) ?? (!a.disabled ? t("users.bulk.skip.enabled") : undefined), run: (a) => updateUser(a.id, { disabled: false }) },
    {
      id: "delete",
      label: t("users.bulk.delete"),
      danger: true,
      skip: self,
      run: (a) => deleteUser(a.id),
      note: <p className="ui-hint ui-flush">{t("users.bulk.deleteNote")}</p>,
      confirm: (count) => ({ phrase: t("users.bulk.phrase", { count }), button: t("users.bulk.deleteButton", { count }) }),
    },
  ];
}

// PolicyCard requires a second factor of every account (ADR-0035,
// addendum 1). Admins and managers need one anyway; this adds users.
// Turning it on names the accounts that have none yet, because they can
// do nothing but set one up from their next request on.
function PolicyCard({ users, policy, onChange }: { users: Account[]; policy: UserPolicy; onChange: (p: UserPolicy) => void }) {
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  const { t } = useTranslation();

  const without = users.filter((u) => !u.disabled && !u.invited && !hasSecondFactor(u)).map((u) => u.username);

  async function save(on: boolean) {
    setBusy(true);
    setError("");
    setDone("");
    try {
      onChange(await setUserPolicy(on));
      setConfirm(false);
      setDone(on ? t("users.policy.on") : t("users.policy.off"));
    } catch (err) {
      setError(usersMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card title={t("users.policy.title")}>
      <div className="ui-stack">
        <label className="ui-check">
          <input
            type="checkbox"
            checked={policy.requireSecondFactor || confirm}
            disabled={busy || confirm}
            onChange={(e) => {
              if (!e.target.checked) void save(false);
              else if (without.length > 0) setConfirm(true);
              else void save(true);
            }}
          />
          {t("users.policy.require")}
        </label>
        <p className="ui-hint ui-flush">{t("users.policy.hint")}</p>
        {confirm && (
          <div className="ui-stack" role="alertdialog" aria-labelledby="policy-confirm-title">
            <h3 id="policy-confirm-title" className="ui-flush">
              {t("users.policy.without", { count: without.length })}
            </h3>
            <p className="ui-flush">
              {without.map((n, i) => (
                <span key={n}>
                  {i > 0 && ", "}
                  <strong>{n}</strong>
                </span>
              ))}
              . {t("users.policy.withoutText")}
            </p>
            <div className="ui-row">
              <Button variant="primary" disabled={busy} onClick={() => void save(true)}>
                {t("users.policy.confirm")}
              </Button>
              <Button disabled={busy} onClick={() => setConfirm(false)}>
                {t("common.actions.cancel")}
              </Button>
            </div>
          </div>
        )}
        {error && <Notice tone="err" title={error} />}
        {done && <Notice tone="ok" title={done} />}
      </div>
    </Card>
  );
}

function RoleSelect({ value, onChange }: { value: Role; onChange: (r: Role) => void }) {
  const { t } = useTranslation();
  return (
    <div className="ui-narrow">
      <Field label={t("users.list.role")} hint={roleHint(value)}>
        <select className="ui-select" value={value} onChange={(e) => onChange(e.target.value as Role)}>
          {roles.map((r) => (
            <option key={r} value={r}>
              {roleName(r)}
            </option>
          ))}
        </select>
      </Field>
    </div>
  );
}

// parkedOf lists, sorted, the parked domains without an agency and those of
// the agency named; an admin hands them to it (ADR-0088 addendum 1).
function parkedOf(parked: readonly ParkedDomain[], agency: string): string[] {
  return parked
    .filter((p) => !p.owner || (agency !== "" && p.owner === agency))
    .map((p) => p.domain)
    .sort();
}

type CreateFormProps = {
  /** Every site, sorted, to pick the new account's sites from. */
  sites: string[];
  /** The parked domains without an agency, sorted, to hand a new agency. */
  parked: string[];
  onCreated: (username: string, inv: Invitation) => void;
  onCancel: () => void;
};

function CreateForm({ sites, parked, onCreated, onCancel }: CreateFormProps) {
  const [username, setUsername] = useState("");
  const [role, setRole] = useState<Role>("user");
  const [email, setEmail] = useState("");
  const [picked, setPicked] = useState<string[]>([]);
  const [pickedParked, setPickedParked] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const { t } = useTranslation();

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const r = await createUser(username.trim(), role, email.trim(), picked, pickedParked);
      onCreated(r.user.username, r.invitation);
    } catch (err) {
      setError(usersMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <form className="ui-stack" onSubmit={(e) => void submit(e)} noValidate aria-label={t("users.invite.title")}>
      <div className="ui-narrow">
        <Field label={t("users.invite.username")} hint={t("users.invite.usernameHint")}>
          <input
            className="ui-input"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
          />
        </Field>
      </div>
      <RoleSelect value={role} onChange={setRole} />
      <div className="ui-narrow">
        <Field label={t("users.invite.email")} hint={t("users.invite.emailHint")}>
          <input
            className="ui-input"
            type="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            autoComplete="off"
            maxLength={254}
            spellCheck={false}
          />
        </Field>
      </div>
      {isGrantee(role) ? (
        <SitePicker
          sites={sites}
          value={picked}
          onChange={setPicked}
          legend={t("users.invite.sites")}
          hint={role === "agency" ? t("users.invite.sitesHint") + " " + t("users.invite.sitesAgencyHint") + " " + t("users.invite.parkedHint") : t("users.invite.sitesHint")}
          {...(role === "agency" && { parked: { domains: parked, value: pickedParked, onChange: setPickedParked } })}
        />
      ) : (
        <div className="ui-field">
          <span className="ui-field-label">{t("users.invite.sites")}</span>
          <p className="ui-hint ui-flush">{t("users.invite.reachesAll", { role: roleName(role), count: sites.length })}</p>
        </div>
      )}
      {error && <Notice tone="err" title={error} />}
      <div className="ui-row">
        <Button type="submit" variant="primary" disabled={busy || username.trim() === ""}>
          {busy ? t("users.invite.creating") : t("users.invite.submit")}
        </Button>
        <Button onClick={onCancel}>{t("common.actions.cancel")}</Button>
      </div>
    </form>
  );
}

function LinkCard({ username, invitation, onClose }: { username: string; invitation: Invitation; onClose: () => void }) {
  const [copied, setCopied] = useState("");
  const { t } = useTranslation();
  const link = inviteLink(invitation.token);

  async function copy() {
    try {
      await navigator.clipboard.writeText(link);
      setCopied(t("common.status.copied"));
    } catch {
      setCopied(t("users.link.copyFailed"));
    }
  }

  return (
    <Card title={t("users.link.title", { name: username })}>
      <div className="ui-stack">
        {invitation.emailedTo && (
          <Notice tone="ok" title={t("users.link.emailed", { email: invitation.emailedTo })}>
            {t("users.link.emailedHint")}
          </Notice>
        )}
        <p className="ui-flush">
          <Trans i18nKey="users.link.text" values={{ name: username }} components={{ time: <RelTime iso={invitation.expiresAt} /> }} />
        </p>
        <input className="ui-input ui-mono" aria-label={t("users.link.label")} value={link} readOnly onFocus={(e) => e.target.select()} />
        {copied && <p role="status" className="ui-hint ui-flush">{copied}</p>}
        <div className="ui-row">
          <Button variant="primary" onClick={() => void copy()}>
            {t("users.link.copy")}
          </Button>
          <Button onClick={onClose}>{t("users.link.done")}</Button>
        </div>
      </div>
    </Card>
  );
}

// InvitationCard makes a new invitation link for an account that has not
// set a password yet, for example after the first link expired. The old
// link stops working; the new one can go to an address again.
function InvitationCard({ account: a, onLink }: { account: Account; onLink: (username: string, inv: Invitation) => void }) {
  const { t } = useTranslation();
  const [email, setEmail] = useState(a.email ? "" : a.unconfirmedEmail);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      onLink(a.username, await renewInvitation(a.id, email.trim()));
    } catch (err) {
      setError(usersMessage(err));
      setBusy(false);
    }
  }

  return (
    <Card title={t("users.account.invitation")}>
      <form className="ui-stack" onSubmit={(e) => void submit(e)} noValidate aria-label={t("users.account.invitation")}>
        <p className="ui-flush">
          {a.invitationExpiresAt ? (
            <Trans i18nKey="users.account.invitationOpen" values={{ name: a.username }} components={{ time: <RelTime iso={a.invitationExpiresAt} /> }} />
          ) : (
            t("users.account.invitationExpired", { name: a.username })
          )}
        </p>
        <div className="ui-narrow">
          <Field label={t("users.invite.email")} hint={t("users.account.invitationEmailHint")}>
            <input
              className="ui-input"
              type="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              autoComplete="off"
              maxLength={254}
              spellCheck={false}
            />
          </Field>
        </div>
        {error && <Notice tone="err" title={error} />}
        <div className="ui-row">
          <Button type="submit" variant="primary" disabled={busy}>
            <PaperPlaneTilt size={16} aria-hidden="true" />
            {email.trim() ? t("users.account.inviteAgainEmail") : t("users.account.inviteAgainLink")}
          </Button>
        </div>
      </form>
    </Card>
  );
}

type ViewProps = {
  account: Account;
  policy: UserPolicy;
  self: boolean;
  sites: string[];
  /** Every parked domain, with the agency that owns it. */
  parked: ParkedDomain[];
  back: ReactNode;
  onChange: () => Promise<void>;
  onLink: (username: string, inv: Invitation) => void;
  onDeleted: (msg: string) => Promise<void>;
};

// MaxSitesCard sets how many sites an agency may hold before it can create
// no more (ADR-0088); sites granted by an admin count as well.
function MaxSitesCard({ account: a, held, busy, onSave }: { account: Account; held: number | null; busy: boolean; onSave: (n: number) => Promise<void> }) {
  const { t } = useTranslation();
  const [value, setValue] = useState(String(a.maxSites));
  useEffect(() => setValue(String(a.maxSites)), [a.maxSites]);
  const n = Number(value);
  const valid = value.trim() !== "" && Number.isInteger(n) && n >= 0 && n <= 1000;
  return (
    <Card title={t("users.account.ownSites")}>
      <form
        className="ui-stack"
        onSubmit={(e) => {
          e.preventDefault();
          if (valid) void onSave(n);
        }}
      >
        <div className="ui-narrow">
          <Field label={t("users.account.maxSites")} hint={t("users.account.maxSitesHint", { name: a.username })}>
            <input className="ui-input" type="number" inputMode="numeric" min={0} max={1000} step={1} value={value} onChange={(e) => setValue(e.target.value)} />
          </Field>
        </div>
        {held !== null && <p className="ui-hint ui-flush">{t("users.account.maxSitesHeld", { held, max: a.maxSites })}</p>}
        <div className="ui-row">
          <Button type="submit" variant="primary" disabled={busy || !valid || n === a.maxSites}>
            {t("users.account.saveMaxSites")}
          </Button>
        </div>
      </form>
    </Card>
  );
}

// AccountView manages one account: its role, its sites, how it signs in,
// and whether it exists at all.
function AccountView({ account: a, policy, self, sites, parked, back, onChange, onLink, onDeleted }: ViewProps) {
  const [role, setRole] = useState<Role>(a.role);
  const [grants, setGrantsState] = useState<string[] | null>(null);
  const [confirm, setConfirm] = useState<"" | "reset" | "delete">("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  const { t } = useTranslation();

  // The parked domains an agency owns, picked in the same list as its sites
  // (ADR-0088 addendum 1).
  const [owned, setOwned] = useState<string[] | null>(null);

  useEffect(() => {
    if (self || !isGrantee(a.role)) return;
    getGrants(a.id)
      .then(setGrantsState)
      .catch((err: unknown) => setError(usersMessage(err)));
    if (a.role !== "agency") return;
    getOwnedParked(a.id)
      .then(setOwned)
      .catch((err: unknown) => setError(usersMessage(err)));
  }, [a.id, a.role, self]);

  const agency = a.role === "agency";
  // Offered: the parked domains without an agency and the agency's own.
  const parkedOptions = [...new Set([...parkedOf(parked, a.username), ...(owned ?? [])])].sort();

  async function act(f: () => Promise<string>) {
    setBusy(true);
    setError("");
    setDone("");
    try {
      const msg = await f();
      setConfirm("");
      setDone(msg);
      await onChange();
    } catch (err) {
      setError(usersMessage(err));
    } finally {
      setBusy(false);
    }
  }

  const head = (
    <PageHead
      title={t("users.account.title", { name: a.username })}
      description={
        <span className="ui-row">
          {roleName(a.role)}
          <StatusBadges a={a} />
        </span>
      }
      actions={back}
    />
  );

  if (self) {
    return (
      <>
        {head}
        <Notice tone="info" title={t("users.account.self")}>
          {t("users.account.selfText")}
        </Notice>
      </>
    );
  }

  return (
    <>
      {head}
      {error && <Notice tone="err" title={error} />}
      {done && <Notice tone="ok" title={done} />}

      <Card title={t("users.account.details")}>
        <dl className="ui-facts">
          <dt>{t("users.account.email")}</dt>
          <dd>
            <EmailLine a={a} />
          </dd>
          <dt>{t("users.list.lastLogin")}</dt>
          <dd>
            <LastLogin a={a} />
          </dd>
        </dl>
      </Card>

      {a.invited && <InvitationCard account={a} onLink={onLink} />}

      <Card title={t("users.account.role")}>
        <form
          className="ui-stack"
          onSubmit={(e) => {
            e.preventDefault();
            void act(async () => {
              await updateUser(a.id, { role });
              return t("users.account.roleChanged");
            });
          }}
        >
          <RoleSelect value={role} onChange={setRole} />
          <div className="ui-row">
            <Button type="submit" variant="primary" disabled={busy || role === a.role}>
              {t("users.account.saveRole")}
            </Button>
          </div>
        </form>
      </Card>

      {reachesAll(a.role) && (
        <Card title={t("users.account.sites")}>
          <p className="ui-flush">{t("users.account.reachesAll", { name: a.username, role: roleName(a.role), count: sites.length })}</p>
        </Card>
      )}

      {isGrantee(a.role) && (
        <Card title={t("users.account.sites")}>
          {grants === null || (agency && owned === null) ? (
            <p aria-busy="true">{t("users.account.loadingSites")}</p>
          ) : (
            <form
              className="ui-stack"
              onSubmit={(e) => {
                e.preventDefault();
                void act(async () => {
                  const g = await setGrants(a.id, grants);
                  setGrantsState(g);
                  const msg = g.length === 0 ? t("users.account.noneGranted") : t("users.account.granted", { sites: g.join(", ") });
                  if (!agency || owned === null) return msg;
                  const d = await setOwnedParked(a.id, owned);
                  setOwned(d);
                  return msg + " " + (d.length === 0 ? t("users.account.parkedNone", { name: a.username }) : t("users.account.parkedSaved", { name: a.username, domains: d.join(", ") }));
                });
              }}
            >
              <SitePicker
                sites={sites}
                value={grants}
                onChange={setGrantsState}
                legend={t("users.account.sitesLegend", { name: a.username })}
                {...(agency &&
                  owned !== null && {
                    hint: t("users.account.parkedHint", { name: a.username }),
                    parked: { domains: parkedOptions, value: owned, onChange: setOwned },
                  })}
              />
              <div className="ui-row">
                <Button type="submit" variant="primary" disabled={busy}>
                  {t("users.account.saveSites")}
                </Button>
              </div>
            </form>
          )}
        </Card>
      )}

      {a.role === "agency" && (
        <MaxSitesCard
          account={a}
          held={grants?.length ?? null}
          busy={busy}
          onSave={(n) =>
            act(async () => {
              await updateUser(a.id, { maxSites: n });
              return t("users.account.maxSitesSaved", { n });
            })
          }
        />
      )}

      <Card title={t("users.account.signIn")}>
        <div className="ui-stack">
          {a.role === "user" && policy.requireSecondFactor && (
            <>
              <label className="ui-check">
                <input type="checkbox" checked disabled />
                {t("users.account.requireSecondFactor")}
              </label>
              <p className="ui-hint ui-flush">
                <Trans i18nKey="users.account.requiredForAll" components={{ a: <a href={usersHash()} /> }} />
              </p>
            </>
          )}
          {a.role === "user" && !policy.requireSecondFactor && (
            <label className="ui-check">
              <input
                type="checkbox"
                checked={a.requireSecondFactor}
                disabled={busy}
                onChange={(e) => {
                  const on = e.target.checked;
                  void act(async () => {
                    await updateUser(a.id, { requireSecondFactor: on });
                    return on ? t("users.account.secondFactorRequired") : t("users.account.secondFactorOptional");
                  });
                }}
              />
              {t("users.account.requireSecondFactor")}
            </label>
          )}
          {confirm === "reset" ? (
            <div className="ui-stack" role="alertdialog" aria-labelledby="user-reset-title">
              <h3 id="user-reset-title" className="ui-flush">
                {t("users.account.resetTitle", { name: a.username })}
              </h3>
              <p className="ui-flush">{t("users.account.resetText")}</p>
              <div className="ui-row">
                <Button
                  variant="danger"
                  disabled={busy}
                  onClick={() =>
                    void act(async () => {
                      onLink(a.username, await resetUser(a.id));
                      return "";
                    })
                  }
                >
                  {t("users.account.resetConfirm", { name: a.username })}
                </Button>
                <Button disabled={busy} onClick={() => setConfirm("")}>
                  {t("common.actions.cancel")}
                </Button>
              </div>
            </div>
          ) : (
            <div className="ui-row">
              <Button onClick={() => setConfirm("reset")}>{t("users.account.reset")}</Button>
            </div>
          )}
        </div>
      </Card>

      <Card title={t("users.account.disableTitle")}>
        <div className="ui-stack">
          <p className="ui-flush">
            {a.disabled
              ? t("users.account.disabledText")
              : t("users.account.disableText")}
          </p>
          {confirm === "delete" ? (
            <div className="ui-stack" role="alertdialog" aria-labelledby="user-delete-title">
              <h3 id="user-delete-title" className="ui-flush">
                {t("users.account.deleteTitle", { name: a.username })}
              </h3>
              <p className="ui-flush">{t("users.account.deleteText")}</p>
              <div className="ui-row">
                <Button
                  variant="danger"
                  disabled={busy}
                  onClick={() => {
                    setBusy(true);
                    setError("");
                    deleteUser(a.id)
                      .then(() => onDeleted(t("users.account.deleted", { name: a.username })))
                      .catch((err: unknown) => {
                        setError(usersMessage(err));
                        setBusy(false);
                      });
                  }}
                >
                  {t("users.account.deleteConfirm", { name: a.username })}
                </Button>
                <Button disabled={busy} onClick={() => setConfirm("")}>
                  {t("common.actions.cancel")}
                </Button>
              </div>
            </div>
          ) : (
            <div className="ui-row">
              <Button
                disabled={busy}
                onClick={() =>
                  void act(async () => {
                    await updateUser(a.id, { disabled: !a.disabled });
                    return a.disabled ? t("users.account.enabled") : t("users.account.disabled");
                  })
                }
              >
                {a.disabled ? t("users.account.enable") : t("users.account.disable")}
              </Button>
              <Button variant="danger" onClick={() => setConfirm("delete")}>
                {t("users.account.delete")}
              </Button>
            </div>
          )}
        </div>
      </Card>
    </>
  );
}
