// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it } from "vitest";
import { setLanguage } from "./i18n";
import { mockFetch } from "./test-utils";
import { Users } from "./Users";

const kim = {
  id: 1,
  username: "kim",
  role: "admin",
  disabled: false,
  disabledPage: "builtin-maintenance",
  totpEnabled: true,
  passkeys: 0,
  requireSecondFactor: false,
  invited: false,
  invitationExpiresAt: null,
  email: "kim@example.com",
  unconfirmedEmail: "",
  lastLoginAt: "2026-11-20T12:00:00Z",
};
const uma = { ...kim, id: 2, username: "uma", role: "user", totpEnabled: false, email: "" };
const trial = { ...uma, id: 3, username: "trial", invited: true, email: "", unconfirmedEmail: "", lastLoginAt: null };
const err = (status: number, code: string, message = code) => ({ status, body: { error: { code, message } } });
const parked = (domain: string, owner?: string) => ({
  domain,
  page: "builtin-parked",
  tls: { enabled: false, active: false, notAfter: null },
  ...(owner ? { owner } : {}),
});

// Harness keeps the address query in state, as the app does.
function Harness({ initial = "" }: { initial?: string }) {
  const [query, setQuery] = useState(new URLSearchParams(initial));
  return (
    <>
      <Users me="kim" query={query} onQuery={setQuery} />
      <output data-testid="query">{query.toString()}</output>
    </>
  );
}

describe("Users", () => {
  it("invites someone and shows the link once", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/users": { body: { users: [kim] } },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "POST /api/v1/users": (b) =>
        (b as { username: string }).username === "kim"
          ? err(409, "user_exists")
          : {
              status: 201,
              body: {
                user: { ...uma, username: "mona", role: "manager", invited: true },
                invitation: { token: "T".repeat(43), expiresAt: "2026-11-21T12:00:00Z" },
              },
            },
    });
    render(<Harness initial="new=1" />);
    await user.type(await screen.findByLabelText("Username"), "kim");
    await user.click(screen.getByRole("button", { name: "Create invitation" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("This username is taken.");

    await user.clear(screen.getByLabelText("Username"));
    await user.type(screen.getByLabelText("Username"), "mona");
    await user.selectOptions(screen.getByLabelText("Role"), "manager");
    await user.click(screen.getByRole("button", { name: "Create invitation" }));
    expect(await screen.findByLabelText("Invitation link")).toHaveValue(window.location.origin + "/#/invite/" + "T".repeat(43));
    expect(screen.getByRole("region", { name: "Invitation for mona" })).toBeInTheDocument();
    expect(screen.getByTestId("query")).toHaveTextContent(/^$/);
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ username: "kim", role: "user" });
    expect(calls.filter((c) => c.method === "POST").at(-1)?.body).toEqual({ username: "mona", role: "manager" });
  });

  it("picks the sites of a new user while inviting, with a search when there are many", async () => {
    const user = userEvent.setup();
    const names = ["alpha", "beta", "delta", "epsilon", "eta", "gamma", "iota", "kappa", "theta", "zeta"];
    const calls = mockFetch({
      "GET /api/v1/users": { body: { users: [kim] } },
      "GET /api/v1/sites": { body: { sites: names.map((name) => ({ name, domains: [name + ".example"] })) } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "POST /api/v1/users": {
        status: 201,
        body: {
          user: { ...uma, username: "nora", invited: true, sites: ["beta", "zeta"] },
          invitation: { token: "T".repeat(43), expiresAt: "2026-11-21T12:00:00Z" },
        },
      },
    });
    render(<Harness initial="new=1" />);
    await user.type(await screen.findByLabelText("Username"), "nora");
    const search = await screen.findByLabelText("Find a site");
    expect(screen.getByText("0 of 10 picked")).toBeInTheDocument();

    await user.type(search, "ZE");
    expect(screen.getByLabelText("zeta")).toBeInTheDocument();
    expect(screen.queryByLabelText("alpha")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Pick the 1 match" }));
    await user.click(screen.getByRole("button", { name: "Clear the search" }));
    await user.click(screen.getByLabelText("beta"));
    await user.click(screen.getByLabelText("alpha"));
    expect(screen.getByText("3 of 10 picked")).toBeInTheDocument();
    // A pick comes off again from its chip.
    await user.click(within(screen.getByRole("list", { name: "Picked sites" })).getByRole("button", { name: "Remove alpha" }));
    expect(screen.getByLabelText("alpha")).not.toBeChecked();

    await user.type(search, "nothing");
    expect(screen.getByText("No site matches “nothing”.")).toBeInTheDocument();
    await user.clear(search);

    await user.click(screen.getByRole("button", { name: "Create invitation" }));
    expect(await screen.findByLabelText("Invitation link")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ username: "nora", role: "user", sites: ["beta", "zeta"] });
  });

  it("sends no sites for a manager, who reaches every site", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/users": { body: { users: [kim] } },
      "GET /api/v1/sites": { body: { sites: [{ name: "alpha", domains: [] }, { name: "beta", domains: [] }] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "POST /api/v1/users": {
        status: 201,
        body: { user: { ...uma, username: "max", role: "manager", invited: true }, invitation: { token: "T".repeat(43), expiresAt: "2026-11-21T12:00:00Z" } },
      },
    });
    render(<Harness initial="new=1" />);
    await user.type(await screen.findByLabelText("Username"), "max");
    // Two sites: a plain list without a search.
    await user.click(await screen.findByLabelText("alpha"));
    expect(screen.queryByLabelText("Find a site")).not.toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText("Role"), "agency");
    expect(screen.getByText(/count towards the agency's maximum/)).toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText("Role"), "manager");
    expect(screen.queryByLabelText("alpha")).not.toBeInTheDocument();
    expect(screen.getByText("The role Manager reaches every site, 2 sites today.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Create invitation" }));
    expect(await screen.findByLabelText("Invitation link")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ username: "max", role: "manager" });
  });

  it("shows which sites each account reaches and filters by site", async () => {
    const user = userEvent.setup();
    const site = (name: string) => ({ name, domains: [name + ".example"] });
    mockFetch({
      "GET /api/v1/users": {
        body: {
          users: [
            kim,
            { ...uma, sites: ["alpha", "beta", "delta", "gamma"] },
            { ...uma, id: 3, username: "ada", role: "agency", sites: ["beta"] },
            { ...uma, id: 4, username: "ned", role: "user" },
          ],
        },
      },
      "GET /api/v1/sites": { body: { sites: ["alpha", "beta", "delta", "gamma", "omega"].map(site) } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
    });
    render(<Harness />);
    const row = (name: string) => screen.getByRole("link", { name }).closest("tr") as HTMLElement;
    await screen.findByRole("link", { name: "uma" });
    expect(row("uma")).toHaveTextContent("alpha, beta, delta, +1 more");
    expect(within(row("uma")).getByRole("link", { name: "alpha" })).toHaveAttribute("href", "#/sites/alpha");
    expect(within(row("uma")).getByRole("link", { name: "+1 more" })).toHaveAttribute("href", "#/users?user=uma");
    expect(row("ada")).toHaveTextContent("beta");
    expect(row("ned")).toHaveTextContent("None");
    expect(screen.getByText("kim").closest("tr")).toHaveTextContent("All sites (5)");

    await user.selectOptions(screen.getByLabelText("Filter by site"), "gamma");
    expect(screen.getByTestId("query")).toHaveTextContent("site=gamma");
    expect(screen.getByRole("link", { name: "uma" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "ada" })).toBeNull();
    expect(screen.queryByRole("link", { name: "ned" })).toBeNull();
    expect(screen.getByText("kim")).toBeInTheDocument();
  });

  it("emails the invitation when an address is given", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/users": { body: { users: [kim] } },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "POST /api/v1/users": {
        status: 201,
        body: {
          user: { ...uma, username: "anna", invited: true },
          invitation: { token: "T".repeat(43), expiresAt: "2026-11-21T12:00:00Z", emailedTo: "anna@example.com" },
        },
      },
    });
    render(<Harness initial="new=1" />);
    await user.type(await screen.findByLabelText("Username"), "anna");
    await user.type(screen.getByLabelText("Email (optional)"), "anna@example.com");
    await user.click(screen.getByRole("button", { name: "Create invitation" }));
    expect(await screen.findByText("The link was emailed to anna@example.com.")).toBeInTheDocument();
    expect(screen.getByLabelText("Invitation link")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ username: "anna", role: "user", email: "anna@example.com" });
  });

  it("lists accounts with filters in the address and no actions on the own account", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/users": { body: { users: [kim, uma] } },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
    });
    render(<Harness />);
    const table = await screen.findByRole("table", { name: "Users" });
    const rows = within(table).getAllByRole("row").slice(1);
    expect(rows).toHaveLength(2);
    expect(within(rows[0]!).getByText("You")).toBeInTheDocument();
    expect(within(rows[0]!).queryByRole("link", { name: /Manage/ })).not.toBeInTheDocument();
    expect(within(rows[1]!).getByRole("link", { name: "Manage uma" })).toHaveAttribute("href", "#/users?user=uma");
    expect(within(rows[1]!).getByText("No second factor")).toBeInTheDocument();

    await user.selectOptions(screen.getByLabelText("Role"), "user");
    expect(screen.getByTestId("query")).toHaveTextContent("role=user");
    expect(within(table).getAllByRole("row")).toHaveLength(2);
  });

  it("grants sites to a user and requires a second factor", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/users": { body: { users: [kim, uma] } },
      "GET /api/v1/sites": { body: { sites: [{ name: "alpha" }, { name: "beta" }] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "GET /api/v1/users/2/grants": { body: { sites: ["alpha"] } },
      "PUT /api/v1/users/2/grants": (b) => ({ body: b }),
      "PUT /api/v1/users/2": (b) => ({ body: { ...uma, ...(b as object) } }),
    });
    render(<Harness initial="user=uma" />);
    expect(await screen.findByRole("checkbox", { name: "alpha" })).toBeChecked();
    await user.click(screen.getByRole("checkbox", { name: "beta" }));
    await user.click(screen.getByRole("button", { name: "Save sites" }));
    expect(await screen.findByText("Sites: alpha, beta.")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ sites: ["alpha", "beta"] });

    await user.click(screen.getByRole("checkbox", { name: "Require a second factor" }));
    expect(await screen.findByText(/now required/)).toBeInTheDocument();
    expect(calls.filter((c) => c.method === "PUT").at(-1)?.body).toEqual({ requireSecondFactor: true });
  });

  it("grants sites to an agency and sets its maximum number of sites", async () => {
    const user = userEvent.setup();
    const ada = { ...uma, id: 3, username: "ada", role: "agency", maxSites: 0 };
    const calls = mockFetch({
      "GET /api/v1/users": { body: { users: [kim, ada] } },
      "GET /api/v1/sites": { body: { sites: [{ name: "alpha" }, { name: "beta" }] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "GET /api/v1/users/3/grants": { body: { sites: ["alpha"] } },
      "GET /api/v1/users/3/parked-domains": { body: { parkedDomains: [] } },
      "PUT /api/v1/users/3": (b) => ({ body: { ...ada, ...(b as object) } }),
    });
    render(<Harness initial="user=ada" />);
    expect(await screen.findByRole("checkbox", { name: "alpha" })).toBeChecked();
    // An agency always needs a second factor: no switch for it.
    expect(screen.queryByRole("checkbox", { name: "Require a second factor" })).not.toBeInTheDocument();
    expect(screen.getByText("Holds 1 of 0.")).toBeInTheDocument();

    const max = screen.getByLabelText("Maximum number of sites");
    await user.clear(max);
    await user.type(max, "1001");
    expect(screen.getByRole("button", { name: "Save maximum" })).toBeDisabled();
    await user.clear(max);
    await user.type(max, "5");
    await user.click(screen.getByRole("button", { name: "Save maximum" }));
    expect(await screen.findByText("Maximum: 5 sites.")).toBeInTheDocument();
    expect(calls.filter((c) => c.method === "PUT").at(-1)?.body).toEqual({ maxSites: 5 });
  });

  it("hands parked domains to a new agency while inviting", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/users": { body: { users: [kim] } },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "GET /api/v1/parked-domains": { body: { parkedDomains: [parked("free.example"), parked("other.example"), parked("taken.example", "bea")] } },
      "POST /api/v1/users": {
        status: 201,
        body: { user: { ...uma, username: "ada", role: "agency", invited: true }, invitation: { token: "T".repeat(43), expiresAt: "2026-11-21T12:00:00Z" } },
      },
    });
    render(<Harness initial="new=1" />);
    await user.type(await screen.findByLabelText("Username"), "ada");
    // Only agencies own parked domains.
    expect(screen.queryByRole("checkbox", { name: /free\.example/ })).not.toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText("Role"), "agency");
    // Parked domains share the list with the sites and are marked.
    const group = screen.getByRole("group", { name: "Sites" });
    expect(within(group).getByRole("checkbox", { name: "free.example Parked" })).toBeInTheDocument();
    // A domain of another agency is not offered.
    expect(within(group).queryByRole("checkbox", { name: /taken\.example/ })).not.toBeInTheDocument();
    await user.click(within(group).getByRole("checkbox", { name: /free\.example/ }));
    await user.click(screen.getByRole("button", { name: "Create invitation" }));
    expect(await screen.findByLabelText("Invitation link")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ username: "ada", role: "agency", parkedDomains: ["free.example"] });
  });

  it("sets the parked domains of an agency on its page", async () => {
    const user = userEvent.setup();
    const ada = { ...uma, id: 3, username: "ada", role: "agency", maxSites: 0 };
    const calls = mockFetch({
      "GET /api/v1/users": { body: { users: [kim, ada] } },
      "GET /api/v1/sites": { body: { sites: [{ name: "alpha" }] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "GET /api/v1/parked-domains": { body: { parkedDomains: [parked("mine.example", "ada"), parked("free.example"), parked("taken.example", "bea")] } },
      "GET /api/v1/users/3/grants": { body: { sites: ["alpha"] } },
      "PUT /api/v1/users/3/grants": (b) => ({ body: b }),
      "GET /api/v1/users/3/parked-domains": { body: { parkedDomains: ["mine.example"] } },
      "PUT /api/v1/users/3/parked-domains": (b) => ({ body: b }),
    });
    render(<Harness initial="user=ada" />);
    const group = await screen.findByRole("group", { name: "Sites ada may work on" });
    expect(within(group).getByRole("checkbox", { name: "alpha" })).toBeChecked();
    expect(within(group).getByRole("checkbox", { name: "mine.example Parked" })).toBeChecked();
    expect(within(group).getByRole("checkbox", { name: "free.example Parked" })).not.toBeChecked();
    expect(within(group).queryByRole("checkbox", { name: /taken\.example/ })).not.toBeInTheDocument();
    await user.click(within(group).getByRole("checkbox", { name: /mine\.example/ }));
    await user.click(within(group).getByRole("checkbox", { name: /free\.example/ }));
    await user.click(screen.getByRole("button", { name: "Save sites" }));
    expect(await screen.findByText(/ada owns: free\.example\./)).toBeInTheDocument();
    const puts = calls.filter((c) => c.method === "PUT");
    expect(puts.map((c) => [c.path, c.body])).toEqual([
      ["/api/v1/users/3/grants", { sites: ["alpha"] }],
      ["/api/v1/users/3/parked-domains", { parkedDomains: ["free.example"] }],
    ]);
  });

  it("shows no actions for the own account", async () => {
    mockFetch({
      "GET /api/v1/users": { body: { users: [kim, uma] } },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
    });
    render(<Harness initial="user=kim" />);
    expect(await screen.findByText("This is your own account.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Delete|Disable|Reset/ })).not.toBeInTheDocument();
  });

  it("explains the last admin", async () => {
    const user = userEvent.setup();
    const ada = { ...kim, id: 3, username: "ada" };
    mockFetch({
      "GET /api/v1/users": { body: { users: [kim, ada] } },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "PUT /api/v1/users/3": err(409, "last_admin"),
    });
    render(<Harness initial="user=ada" />);
    await user.click(await screen.findByRole("button", { name: "Disable" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("last enabled admin");
  });

  it("resets an account and shows the new link", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/users": { body: { users: [kim, uma] } },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "GET /api/v1/users/2/grants": { body: { sites: [] } },
      "POST /api/v1/users/2/reset": { body: { invitation: { token: "R".repeat(43), expiresAt: "2026-11-21T12:00:00Z" } } },
    });
    render(<Harness initial="user=uma" />);
    await user.click(await screen.findByRole("button", { name: "Reset password and second factor" }));
    await user.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Reset uma" }));
    expect(await screen.findByRole("heading", { name: "Invitation for uma" })).toBeInTheDocument();
    expect(screen.getByLabelText("Invitation link")).toHaveValue(window.location.origin + "/#/invite/" + "R".repeat(43));
  });

  it("deletes an account after asking", async () => {
    const user = userEvent.setup();
    let list = [kim, uma];
    const calls = mockFetch({
      "GET /api/v1/users": () => ({ body: { users: list } }),
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "GET /api/v1/users/2/grants": { body: { sites: [] } },
      "DELETE /api/v1/users/2": () => {
        list = [kim];
        return { status: 204 };
      },
    });
    render(<Harness initial="user=uma" />);
    await user.click(await screen.findByRole("button", { name: "Delete account" }));
    await user.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Delete uma" }));
    expect(await screen.findByText("Account uma deleted.")).toBeInTheDocument();
    expect(calls.some((c) => c.method === "DELETE")).toBe(true);
    expect(screen.getByRole("table", { name: "Users" })).toBeInTheDocument();
  });

  it("requires a second factor of every account after naming those without one", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/users": { body: { users: [kim, uma] } },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "PUT /api/v1/users/policy": (b) => ({ body: b }),
    });
    render(<Harness />);
    const box = await screen.findByRole("checkbox", { name: "Require a second factor for every account" });
    expect(box).not.toBeChecked();
    await user.click(box);
    const dialog = screen.getByRole("alertdialog", { name: "1 account has no second factor yet" });
    expect(dialog).toHaveTextContent("uma");
    expect(calls.some((c) => c.method === "PUT")).toBe(false);

    await user.click(within(dialog).getByRole("button", { name: "Require for every account" }));
    expect(await screen.findByText("Every account now needs a second factor.")).toBeInTheDocument();
    expect(box).toBeChecked();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ requireSecondFactor: true });

    await user.click(box);
    expect(await screen.findByText("A second factor is optional again for users.")).toBeInTheDocument();
    expect(calls.filter((c) => c.method === "PUT").at(-1)?.body).toEqual({ requireSecondFactor: false });
  });

  it("shows the per-account demand as set while every account needs one", async () => {
    mockFetch({
      "GET /api/v1/users": { body: { users: [kim, uma] } },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: true } },
      "GET /api/v1/users/2/grants": { body: { sites: [] } },
    });
    render(<Harness initial="user=uma" />);
    const box = await screen.findByRole("checkbox", { name: "Require a second factor" });
    expect(box).toBeChecked();
    expect(box).toBeDisabled();
    expect(screen.getByText(/Required for every account/)).toBeInTheDocument();
  });

  it("shows the address and last login and invites an expired invitation again", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/users": { body: { users: [kim, uma, trial] } },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "GET /api/v1/users/3/grants": { body: { sites: [] } },
      "POST /api/v1/users/3/invitation": (b) =>
        (b as { email: string }).email === "x"
          ? err(422, "invalid_argument", "auth: enter a single address like name@example.com")
          : { body: { invitation: { token: "N".repeat(43), expiresAt: "2026-12-05T12:00:00Z", emailedTo: "trial@example.com" } } },
    });
    const { unmount } = render(<Harness />);
    const table = await screen.findByRole("table", { name: "Users" });
    const rows = within(table).getAllByRole("row").slice(1);
    expect(within(rows[0]!).getByText("kim@example.com")).toBeInTheDocument();
    expect(within(rows[2]!).getByText("Never")).toBeInTheDocument();
    expect(within(rows[1]!).queryByRole("link", { name: /again/ })).not.toBeInTheDocument();
    const again = within(rows[2]!).getByRole("link", { name: "Invite trial again" });
    expect(again).toHaveAttribute("href", "#/users?user=trial");

    unmount();
    render(<Harness initial="user=trial" />);
    const card = await screen.findByRole("form", { name: "Invitation" });
    expect(within(card).getByText(/expired before it was accepted/)).toBeInTheDocument();
    await user.type(within(card).getByLabelText("Email (optional)"), "x");
    await user.click(within(card).getByRole("button", { name: "Send new invitation" }));
    expect(await within(card).findByRole("alert")).toHaveTextContent(/single address/);

    await user.clear(within(card).getByLabelText("Email (optional)"));
    await user.type(within(card).getByLabelText("Email (optional)"), "trial@example.com");
    await user.click(within(card).getByRole("button", { name: "Send new invitation" }));
    expect(await screen.findByText("The link was emailed to trial@example.com.")).toBeInTheDocument();
    expect(screen.getByLabelText("Invitation link")).toHaveValue(window.location.origin + "/#/invite/" + "N".repeat(43));
    expect(calls.filter((c) => c.method === "POST").at(-1)?.body).toEqual({ email: "trial@example.com" });
  });

  it("makes a new link without an address, keeping the invitation's address in the field", async () => {
    const user = userEvent.setup();
    const open = { ...trial, invitationExpiresAt: "2026-12-04T12:00:00Z", unconfirmedEmail: "trial@example.com" };
    const calls = mockFetch({
      "GET /api/v1/users": { body: { users: [kim, open] } },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
      "GET /api/v1/users/3/grants": { body: { sites: [] } },
      "POST /api/v1/users/3/invitation": { body: { invitation: { token: "M".repeat(43), expiresAt: "2026-12-05T12:00:00Z" } } },
    });
    render(<Harness initial="user=trial" />);
    const card = await screen.findByRole("form", { name: "Invitation" });
    expect(screen.getByText("(unconfirmed)")).toBeInTheDocument();
    const field = within(card).getByLabelText("Email (optional)");
    expect(field).toHaveValue("trial@example.com");
    await user.clear(field);
    await user.click(within(card).getByRole("button", { name: "Make new invitation link" }));
    expect(await screen.findByLabelText("Invitation link")).toHaveValue(window.location.origin + "/#/invite/" + "M".repeat(43));
    expect(calls.filter((c) => c.method === "POST").at(-1)?.body).toEqual({ email: "" });
  });

  it("speaks German, including the second-factor rule", async () => {
    setLanguage("de");
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/users": { body: { users: [kim, uma] } },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
    });
    render(<Harness />);
    expect(await screen.findByRole("heading", { name: "Benutzer" })).toBeInTheDocument();
    const table = screen.getByRole("table", { name: "Benutzer" });
    expect(within(table).getByText("Kein zweiter Faktor")).toBeInTheDocument();
    expect(within(table).getByRole("link", { name: "uma verwalten" })).toBeInTheDocument();
    expect(within(table).getByRole("columnheader", { name: /Letzter Login/ })).toBeInTheDocument();
    await user.click(screen.getByLabelText("Zweiten Faktor für jedes Konto verlangen"));
    const dialog = screen.getByRole("alertdialog", { name: "1 Konto hat noch keinen zweiten Faktor" });
    expect(within(dialog).getByText("uma").tagName).toBe("STRONG");
    expect(within(dialog).getByRole("button", { name: "Für jedes Konto verlangen" })).toBeInTheDocument();
  });
});

describe("Users bulk actions (ADR-0100)", () => {
  const mailed = { ...trial, id: 4, username: "mona", unconfirmedEmail: "mona@example.com" };
  const routes = (users: unknown[]) => ({
    "GET /api/v1/users": { body: { users } },
    "GET /api/v1/sites": { body: { sites: [] } },
    "GET /api/v1/users/policy": { body: { requireSecondFactor: false } },
    "GET /api/v1/parked-domains": { body: { parkedDomains: [] } },
  });

  it("leaves out the own account and invites again only by email", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      ...routes([kim, uma, trial, mailed]),
      "POST /api/v1/users/4/invitation": { body: { invitation: { token: "t", expiresAt: "2026-12-25T00:00:00Z", emailedTo: "mona@example.com" } } },
    });
    render(<Harness />);
    await user.click(await screen.findByRole("button", { name: "Select" }));
    await user.click(screen.getByRole("checkbox", { name: "Select all accounts shown" }));
    const bar = screen.getByRole("region", { name: "Selected accounts" });
    expect(bar).toHaveTextContent("4 selected");
    expect(within(bar).getByRole("button", { name: "Invite again (1/4)" })).toBeEnabled();
    expect(within(bar).getByRole("button", { name: "Disable (3/4)" })).toBeEnabled();
    expect(within(bar).getByRole("button", { name: "Enable (0/4)" })).toBeDisabled();
    await user.click(within(bar).getByRole("button", { name: "Invite again (1/4)" }));
    const panel = screen.getByRole("region", { name: "Invite again" });
    expect(await within(panel).findByText(/1 done, 3 skipped, 0 failed/)).toBeInTheDocument();
    expect(panel).toHaveTextContent("this is your own account");
    expect(panel).toHaveTextContent("the invitation has no email address");
    expect(calls.find((c) => c.method === "POST")).toEqual({ method: "POST", path: "/api/v1/users/4/invitation", body: { email: "mona@example.com" } });
  });

  it("fails a new link that was not emailed, and deletes after the typed count", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      ...routes([kim, uma, mailed]),
      "POST /api/v1/users/4/invitation": { body: { invitation: { token: "t", expiresAt: "2026-12-25T00:00:00Z" } } },
      "DELETE /api/v1/users/2": { status: 204 },
      "DELETE /api/v1/users/4": { status: 204 },
    });
    render(<Harness />);
    await user.click(await screen.findByRole("button", { name: "Select" }));
    await user.click(screen.getByRole("checkbox", { name: "Select uma" }));
    await user.click(screen.getByRole("checkbox", { name: "Select mona" }));
    const bar = screen.getByRole("region", { name: "Selected accounts" });
    await user.click(within(bar).getByRole("button", { name: "Invite again (1/2)" }));
    let panel = screen.getByRole("region", { name: "Invite again" });
    expect(await within(panel).findByText(/The new link was not sent by email/)).toBeInTheDocument();
    await user.click(within(panel).getByRole("button", { name: "Close" }));
    await user.click(screen.getByRole("checkbox", { name: "Select uma" }));
    await user.click(within(screen.getByRole("region", { name: "Selected accounts" })).getByRole("button", { name: "Delete" }));
    panel = screen.getByRole("region", { name: "Delete" });
    await user.type(within(panel).getByRole("textbox"), "2 accounts");
    await user.click(within(panel).getByRole("button", { name: "Delete 2 accounts" }));
    expect(await within(panel).findByText(/2 done/)).toBeInTheDocument();
    expect(calls.filter((c) => c.method === "DELETE").map((c) => c.path)).toEqual(["/api/v1/users/2", "/api/v1/users/4"]);
  });
});
