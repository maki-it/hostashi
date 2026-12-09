// SPDX-License-Identifier: AGPL-3.0-or-later

// Email from a site's PHP mail() (ADR-0097): the switch, the sender, the
// limits, the DNS records to publish and the log.

import { ApiError, request } from "./api";
import i18n from "./i18n";

export type SiteMailEngine = {
  /** off, installing, removing, on or failed; empty when unknown. */
  state: string;
  firewall: boolean;
  running: boolean;
  error?: string;
};

export type DKIMRecord = { name: string; value: string };

export type SenderDomain = {
  domain: string;
  /** Its DKIM record was found: the site may send from it. */
  verified: boolean;
  verifiedAt?: string;
  createdAt: string;
  record: DKIMRecord;
};

export type SiteMail = {
  enabled: boolean;
  paused: boolean;
  sender: string;
  perHour: number;
  perDay: number;
  domains: string[];
  senderDomains: SenderDomain[];
  sentHour: number;
  sentDay: number;
  records: DKIMRecord[];
  engine: SiteMailEngine;
  updatedAt?: string;
};

export type SiteMailChange = Partial<
  Pick<SiteMail, "enabled" | "sender" | "paused" | "perHour" | "perDay">
>;

export type DNSCheck = {
  kind: "dkim" | "spf" | "dmarc";
  name: string;
  want: string;
  found: string[];
  status: "ok" | "missing" | "wrong" | "unknown";
  blocking?: boolean;
};

export type SiteMailLogEntry = {
  id: number;
  at: string;
  sender: string;
  recipients: string;
  count: number;
  size: number;
  messageId: string;
  result: "sent" | "refused" | "limited" | "failed";
  reason?: string;
};

const base = (site: string) => "/sites/" + encodeURIComponent(site) + "/mail";

export const getSiteMail = (site: string) =>
  request<SiteMail>("GET", base(site));
export const setSiteMail = (site: string, change: SiteMailChange) =>
  request<SiteMail>("PATCH", base(site), change);
export const checkSiteMailDNS = (site: string, domain = "") =>
  request<{ domain: string; records: DNSCheck[] }>(
    "GET",
    base(site) +
      "/dns" +
      (domain ? "?domain=" + encodeURIComponent(domain) : ""),
  );

/** dnsDomains are the domains whose records the card offers: www. names
 * are left out where the bare domain is there too, as mail rarely comes
 * from them. */
export function dnsDomains(domains: readonly string[]): string[] {
  return domains.filter(
    (d) => !(d.startsWith("www.") && domains.includes(d.slice(4))),
  );
}
export const addSenderDomain = (site: string, domain: string) =>
  request<SiteMail>("POST", base(site) + "/domains", { domain });
export const verifySenderDomain = (site: string, domain: string) =>
  request<SiteMail>(
    "POST",
    base(site) + "/domains/" + encodeURIComponent(domain) + "/verify",
  );
export const removeSenderDomain = (site: string, domain: string) =>
  request<SiteMail>(
    "DELETE",
    base(site) + "/domains/" + encodeURIComponent(domain),
  );
export const getSiteMailLog = (site: string, limit = 20) =>
  request<SiteMailLogEntry[]>(
    "GET",
    base(site) + "/log?limit=" + String(limit),
  );

/** siteMailMessage words an error of the mail routes. */
export function siteMailMessage(err: unknown): string {
  if (err instanceof ApiError) {
    switch (err.code) {
      case "mail_unavailable":
        return i18n.t("siteMail.errors.unavailable");
      case "forbidden":
        return i18n.t("siteMail.errors.forbidden");
      case "invalid_argument":
        if (err.message.includes("firewall"))
          return i18n.t("siteMail.errors.firewall");
        if (err.message.includes("sender's domain"))
          return i18n.t("siteMail.errors.senderDomain");
        if (err.message.includes("plain address"))
          return i18n.t("siteMail.errors.sender");
        if (err.message.includes("was not found with the site's key"))
          return i18n.t("siteMail.errors.notVerified");
        if (err.message.includes("another site"))
          return i18n.t("siteMail.errors.otherSite");
        if (err.message.includes("domain of the site already"))
          return i18n.t("siteMail.errors.ownDomain");
        if (err.message.includes("change the sender first"))
          return i18n.t("siteMail.errors.senderOnDomain");
        if (err.message.includes("at most"))
          return i18n.t("siteMail.errors.tooMany");
        return err.message;
    }
    return err.message;
  }
  return i18n.t("siteMail.errors.generic");
}
