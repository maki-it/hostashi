// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { groupsForSite } from "./SiteNav";
import { ownTarget, SnippetSettings } from "./Snippets";
import type { Site } from "./sites";
import { sizeProblem } from "./snippets";
import { mockFetch } from "./test-utils";

const site: Site = {
  name: "blog",
  pool: "default",
  state: "active",
  php: "8.4",
  phpPrograms: false,
  phpMode: "",
  disabled: false,
  disabledPage: "builtin-maintenance",
  maintenance: { enabled: false, page: "builtin-maintenance", allowIps: [] },
  domains: ["blog.example.com"],
  tls: { enabled: false, active: false, hsts: false, domains: [], notAfter: null },
  createdAt: "2026-11-19T08:00:00Z",
  updatedAt: "2026-11-19T08:00:00Z",
};

describe("SnippetSettings", () => {
  it("shows the saved snippets without opening the editor", async () => {
    mockFetch({ "GET /api/v1/sites/blog/snippets": { body: { server: "add_header X-A b;", root: "" } } });
    render(<SnippetSettings site={site} />);
    expect(await screen.findByLabelText("Inside the server block")).toHaveTextContent("add_header X-A b;");
    expect(screen.getByText("Empty.")).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Edit snippets" })).toBeEnabled();
  });

  it("says when a site has no snippets", async () => {
    mockFetch({ "GET /api/v1/sites/blog/snippets": { body: { server: "", root: "" } } });
    render(<SnippetSettings site={site} />);
    expect(await screen.findByText("This site has no custom snippets.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Edit snippets" })).toBeInTheDocument();
  });

  it("offers no editor when the snippets do not load", async () => {
    mockFetch({ "GET /api/v1/sites/blog/snippets": { status: 404, body: { error: { code: "not_found", message: "no site" } } } });
    render(<SnippetSettings site={site} />);
    expect(await screen.findByRole("alert")).toHaveTextContent("The site does not exist.");
    expect(screen.queryByRole("button", { name: "Edit snippets" })).not.toBeInTheDocument();
  });

  it("edits the saved snippets and shows the new ones after closing", async () => {
    const calls = mockFetch({
      "GET /api/v1/sites/blog/snippets": { body: { server: "add_header X-A b;", root: "" } },
      "PUT /api/v1/sites/blog/snippets": (b) => ({ body: { ...(b as object), updatedAt: "2026-11-19T22:00:00Z" } }),
    });
    const user = userEvent.setup();
    render(<SnippetSettings site={site} />);

    await user.click(await screen.findByRole("button", { name: "Edit snippets" }));
    const server = await screen.findByRole("textbox", { name: /Inside the server block/ });
    expect(server).toHaveValue("add_header X-A b;");

    await user.type(screen.getByRole("textbox", { name: /Inside location \// }), "expires 1h;");
    await user.click(screen.getByRole("button", { name: "Save snippets" }));

    expect(await screen.findByRole("status")).toHaveTextContent("Snippets saved and active.");
    expect(calls.at(-1)).toEqual({ method: "PUT", path: "/api/v1/sites/blog/snippets", body: { server: "add_header X-A b;", root: "expires 1h;" } });

    await user.click(screen.getByRole("button", { name: "Close snippets" }));
    expect(screen.getByLabelText("Inside location /")).toHaveTextContent("expires 1h;");
    expect(calls.filter((c) => c.method === "GET")).toHaveLength(1);
  });

  it("shows every rejected line", async () => {
    mockFetch({
      "GET /api/v1/sites/blog/snippets": { body: { server: "", root: "" } },
      "PUT /api/v1/sites/blog/snippets": {
        status: 422,
        body: {
          error: { code: "snippet_rejected", message: "a snippet contains directives that are not allowed" },
          problems: { server: [{ line: 2, msg: '"listen" is not allowed in custom snippets' }], root: [{ line: 1, msg: "root: must be inside the site's home directory" }] },
        },
      },
    });
    const user = userEvent.setup();
    render(<SnippetSettings site={site} />);
    await user.click(await screen.findByRole("button", { name: "Edit snippets" }));
    await user.type(await screen.findByRole("textbox", { name: /Inside the server block/ }), "add_header X 1;{enter}listen 81;");
    await user.click(screen.getByRole("button", { name: "Save snippets" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("Some lines are not allowed. Nothing was saved.");
    expect(screen.getByText(/Line 2: "listen" is not allowed/)).toBeInTheDocument();
    expect(screen.getByText(/Line 1: root: must be inside/)).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: /Inside the server block/ })).toHaveAttribute("aria-invalid", "true");
  });

  it("formats a snippet field and says when it cannot", async () => {
    mockFetch({ "GET /api/v1/sites/blog/snippets": { body: { server: "location /a/ {expires 1h;   add_header X-A b;}", root: "" } } });
    const user = userEvent.setup();
    render(<SnippetSettings site={site} />);
    await user.click(await screen.findByRole("button", { name: "Edit snippets" }));
    expect(screen.getByRole("button", { name: "Format Inside location /" })).toBeDisabled();

    await user.click(screen.getByRole("button", { name: "Format Inside the server block" }));
    const server = screen.getByRole("textbox", { name: /Inside the server block/ });
    expect(server).toHaveValue("location /a/ {\n    expires 1h;\n    add_header X-A b;\n}\n");

    await user.type(server, "expires 2h");
    await user.click(screen.getByRole("button", { name: "Format Inside the server block" }));
    expect(screen.getByRole("status")).toHaveTextContent("Not formatted");
    expect(server).toHaveValue("location /a/ {\n    expires 1h;\n    add_header X-A b;\n}\nexpires 2h");
  });

  it("says when the web server refuses", async () => {
    mockFetch({
      "GET /api/v1/sites/blog/snippets": { body: { server: "", root: "" } },
      "PUT /api/v1/sites/blog/snippets": { status: 409, body: { error: { code: "agent_precondition", message: "nginx rejected" } } },
    });
    const user = userEvent.setup();
    render(<SnippetSettings site={site} />);
    await user.click(await screen.findByRole("button", { name: "Edit snippets" }));
    await user.click(await screen.findByRole("button", { name: "Save snippets" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("previous snippets stay active");
  });
});

describe("sizeProblem", () => {
  it("limits each snippet to 64 KiB", () => {
    expect(sizeProblem({ server: "a".repeat(64 * 1024), root: "" })).toBe("");
    expect(sizeProblem({ server: "", root: "a".repeat(64 * 1024 + 1) })).toContain("64 KiB");
    expect(sizeProblem({ server: "ä".repeat(32 * 1024 + 1), root: "" })).toContain("64 KiB");
  });

  it("offers the own target on a reverse proxy site (ADR-0086)", async () => {
    const proxy: Site = { ...site, name: "app", php: "", type: "proxy", proxy: { target: "https://backend.example.net:8443/base", targetHost: false, insecure: false } };
    const calls = mockFetch({
      "GET /api/v1/sites/app/snippets": { body: { server: "", root: "" } },
      "PUT /api/v1/sites/app/snippets": (b) => ({ body: { ...(b as object), updatedAt: "2026-12-01T16:00:00Z" } }),
    });
    const user = userEvent.setup();
    render(<SnippetSettings site={proxy} />);
    expect(screen.getByText(/A reverse proxy site has no files/)).toBeInTheDocument();

    await user.click(await screen.findByRole("button", { name: "Edit snippets" }));
    expect(await screen.findByText("https://backend.example.net:8443")).toBeInTheDocument();
    expect(screen.getByText(/Before Hostashi's proxy_pass/)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Insert example" }));
    await user.click(screen.getByRole("button", { name: "Save snippets" }));
    expect(calls.at(-1)).toEqual({
      method: "PUT",
      path: "/api/v1/sites/app/snippets",
      body: { server: "location /ws/ {\n    proxy_pass https://backend.example.net:8443;\n    proxy_read_timeout 1h;\n}\n", root: "" },
    });
  });

  it("has the nginx tab on reverse proxy sites but not on redirects", () => {
    const tabs = (s: Site) => groupsForSite(s).flatMap((g) => g.tabs.map((t) => t.id));
    expect(tabs({ ...site, php: "", type: "proxy", proxy: { target: "http://10.0.0.5", targetHost: false, insecure: false } })).toContain("nginx");
    expect(tabs({ ...site, php: "", type: "redirect", redirect: { target: "https://new.example.com", status: 301, keepPath: false } })).not.toContain("nginx");
    expect(tabs(site)).toContain("nginx");
  });

  it("takes the own target as the check matches it", () => {
    const at = (target: string) => ownTarget({ ...site, type: "proxy", proxy: { target, targetHost: false, insecure: false } });
    expect(at("http://10.0.0.5")).toBe("http://10.0.0.5");
    expect(at("https://a.example:8443/x/y")).toBe("https://a.example:8443");
    expect(ownTarget(site)).toBe("");
  });
});
