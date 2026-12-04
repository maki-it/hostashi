// SPDX-License-Identifier: AGPL-3.0-or-later

// Panel accounts and their roles (ADR-0035, ADR-0088). Only admins manage accounts,
// in a browser session; a new account gets a one-time invitation link.

import { request } from "./api";
import i18n, { areaErrorText } from "./i18n";
import type { User } from "./auth";

export type Role = "admin" | "manager" | "agency" | "user";

export const roles: readonly Role[] = ["admin", "manager", "agency", "user"];

/** roleName is the role's name for lists and selects, such as "Admin". */
export const roleName = (r: Role): string => (roles.includes(r) ? i18n.t(`users.roles.${r}`) : r);

/** isGrantee reports whether the role reaches only the sites granted to it. */
export const isGrantee = (r: string): boolean => r === "user" || r === "agency";

/** roleHint says in one sentence what the role may do. */
export const roleHint = (r: Role): string => (roles.includes(r) ? i18n.t(`users.roles.${r}Hint`) : "");

export type Account = {
  id: number;
  username: string;
  role: Role;
  disabled: boolean;
  totpEnabled: boolean;
  passkeys: number;
  requireSecondFactor: boolean;
  /** How many sites an agency may hold before it can create no more (ADR-0088). */
  maxSites: number;
  invited: boolean;
  invitationExpiresAt: string | null;
  /** The confirmed address, empty if there is none. */
  email: string;
  /** An address that waits for confirmation: a new one of the account, or the one its open invitation went to. */
  unconfirmedEmail: string;
  /** When the account last logged in; null for never. */
  lastLoginAt: string | null;
  /** The sites granted to a user or agency, sorted; only the list carries them, and never for admins and managers. */
  sites?: string[];
};

/** reachesAll reports whether the role reaches every site without grants. */
export const reachesAll = (r: string): boolean => !isGrantee(r);

export type Invitation = {
  token: string;
  expiresAt: string;
  /** The address the link was emailed to (ADR-0044); missing when it is only shown. */
  emailedTo?: string;
};

const userPath = (id: number) => "/users/" + String(id);

export const listUsers = async () => (await request<{ users: Account[] }>("GET", "/users")).users;

/**
 * createUser invites a new account; sites are granted in the same step and
 * only go along for users and agencies, parked domains only for agencies.
 */
export const createUser = (username: string, role: Role, email = "", sites: string[] = [], parkedDomains: string[] = []) =>
  request<{ user: Account; invitation: Invitation }>("POST", "/users", {
    username,
    role,
    ...(email !== "" && { email }),
    ...(isGrantee(role) && sites.length > 0 && { sites }),
    ...(role === "agency" && parkedDomains.length > 0 && { parkedDomains }),
  });

export const updateUser = (id: number, change: { role?: Role; disabled?: boolean; requireSecondFactor?: boolean; maxSites?: number }) =>
  request<Account>("PUT", userPath(id), change);

export const deleteUser = (id: number) => request<void>("DELETE", userPath(id));

/** renewInvitation makes a new invitation link for an account that has no password yet; the old link stops working. */
export const renewInvitation = async (id: number, email: string) =>
  (await request<{ invitation: Invitation }>("POST", userPath(id) + "/invitation", { email })).invitation;

export const resetUser = async (id: number) => (await request<{ invitation: Invitation }>("POST", userPath(id) + "/reset")).invitation;

/** What applies to every account (ADR-0035, addendum 1). */
export type UserPolicy = { requireSecondFactor: boolean };

export const getUserPolicy = () => request<UserPolicy>("GET", "/users/policy");

export const setUserPolicy = (requireSecondFactor: boolean) => request<UserPolicy>("PUT", "/users/policy", { requireSecondFactor });

/** hasSecondFactor reports whether the account has TOTP or a passkey. */
export const hasSecondFactor = (a: Account) => a.totpEnabled || a.passkeys > 0;

export const getGrants = async (id: number) => (await request<{ sites: string[] }>("GET", userPath(id) + "/grants")).sites;

export const setGrants = async (id: number, sites: string[]) =>
  (await request<{ sites: string[] }>("PUT", userPath(id) + "/grants", { sites })).sites;

export const checkInvitation = async (token: string) =>
  (await request<{ username: string }>("POST", "/invitations/check", { token })).username;

export const acceptInvitation = (token: string, password: string) => request<User>("POST", "/invitations/accept", { token, password });

// inviteLink builds the link the new user opens. The token stays in the URL
// fragment, which the browser never sends to a server.
export const inviteLink = (token: string) => window.location.origin + "/#/invite/" + token;

/** usersMessage explains an error of the account routes in the current language. */
export const usersMessage = (err: unknown): string => areaErrorText("users.errors", err);

/** getOwnedParked lists the parked domains an agency owns (ADR-0088 addendum 1). */
export const getOwnedParked = async (id: number) =>
  (await request<{ parkedDomains: string[] }>("GET", userPath(id) + "/parked-domains")).parkedDomains;

/** setOwnedParked sets the parked domains an agency owns; those it owned before and are not listed go back to the server. */
export const setOwnedParked = async (id: number, parkedDomains: string[]) =>
  (await request<{ parkedDomains: string[] }>("PUT", userPath(id) + "/parked-domains", { parkedDomains })).parkedDomains;
