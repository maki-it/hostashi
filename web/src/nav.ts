// SPDX-License-Identifier: AGPL-3.0-or-later

import {
  ArrowSquareIn,
  Browser,
  Certificate,
  ClockCounterClockwise,
  ListMagnifyingGlass,
  Code,
  Database,
  EnvelopeSimple,
  Gauge,
  GearSix,
  HardDrives,
  Globe,
  Heartbeat,
  type Icon,
  Pulse,
  ShieldCheck,
  Signpost,
  SquaresFour,
  Stack,
  UsersThree,
} from "@phosphor-icons/react";
import i18n from "./i18n";
import type { Catalog } from "./locales/en";
import type { Page } from "./routes";

type NavPage = Page & keyof Catalog["shell"]["nav"]["pages"];
type GroupID = keyof Catalog["shell"]["nav"]["groups"];

/**
 * An entry of the sidebar; its label is shell.nav.pages.<page> in the
 * catalog (ADR-0071). also: more pages the entry stands for, such as the
 * tabs of Runtimes.
 */
export type NavItem = { page: NavPage; icon: Icon; roles: readonly string[]; also?: readonly Page[] };
/** A group of the sidebar; id null is the top without a heading. */
export type NavGroup = { id: GroupID | null; items: readonly NavItem[] };

/** pageLabel is the sidebar label of an entry in the current language. */
export const pageLabel = (i: { page: NavPage }): string => i18n.t(`shell.nav.pages.${i.page}`);

/** groupLabel is the heading of a group in the current language, "" for the top. */
export const groupLabel = (id: GroupID | null): string => (id ? i18n.t(`shell.nav.groups.${id}`) : "");

const all = ["admin", "manager", "agency", "user"] as const;
const staff = ["admin", "manager"] as const;
// Agencies reach their own parked domains (ADR-0088 addendum 1).
const agencies = ["admin", "manager", "agency"] as const;
const admin = ["admin"] as const;

// The sidebar (ADR-0037) and the roles that see each page (ADR-0035, ADR-0088). The
// server decides what a role may do; this only hides what it cannot use.
export const navGroups: readonly NavGroup[] = [
  { id: null, items: [{ page: "home", icon: SquaresFour, roles: all }] },
  {
    id: "hosting",
    items: [
      { page: "sites", icon: Globe, roles: all },
      { page: "databases", icon: Database, roles: all },
      { page: "parked", icon: Signpost, roles: agencies },
      { page: "pages", icon: Browser, roles: staff },
      { page: "limits", icon: Gauge, roles: staff },
      { page: "profiles", icon: Stack, roles: admin },
    ],
  },
  {
    id: "server",
    items: [
      { page: "health", icon: Heartbeat, roles: admin },
      { page: "services", icon: Pulse, roles: admin },
      { page: "system", icon: GearSix, roles: admin },
      { page: "pools", icon: HardDrives, roles: admin },
      { page: "php", icon: Code, roles: admin, also: ["node", "python"] },
      // Everyone with a site sees its snapshots; the server part stays with admins.
      { page: "backups", icon: ClockCounterClockwise, roles: all },
      { page: "firewall", icon: ShieldCheck, roles: admin },
    ],
  },
  {
    id: "administration",
    items: [
      { page: "users", icon: UsersThree, roles: admin },
      { page: "mail", icon: EnvelopeSimple, roles: admin },
      { page: "dns", icon: Certificate, roles: admin },
      { page: "import", icon: ArrowSquareIn, roles: admin },
      { page: "audit", icon: ListMagnifyingGlass, roles: admin },
    ],
  },
];

const items = navGroups.flatMap((g) => g.items.map((item) => ({ ...item, group: g.id })));

// For everyone but admins, Backups holds only the snapshots of their own
// sites (ADR-0088), so it sits with the sites instead of the server.
const siteBackupsGroup = (role: string, page: Page): GroupID | null | undefined => (role !== "admin" && page === "backups" ? "hosting" : undefined);

/** navItem returns the entry of a page and the id of its group, as the role sees it. */
export function navItem(page: Page, role = "admin") {
  const item = items.find((i) => i.page === page || i.also?.includes(page));
  const moved = item && siteBackupsGroup(role, item.page);
  return item && moved ? { ...item, group: moved } : item;
}

/** canSee reports whether a role sees a page in the sidebar. */
export function canSee(role: string, page: Page): boolean {
  return navItem(page)?.roles.includes(role) ?? false;
}

/** navFor returns the groups with the items a role sees; empty groups are left out. */
export function navFor(role: string): NavGroup[] {
  return navGroups
    .map((g) => ({
      id: g.id,
      items: [
        ...g.items.filter((i) => i.roles.includes(role) && (siteBackupsGroup(role, i.page) ?? g.id) === g.id),
        ...items.filter((i) => i.roles.includes(role) && i.group !== g.id && siteBackupsGroup(role, i.page) === g.id),
      ],
    }))
    .filter((g) => g.items.length > 0);
}
