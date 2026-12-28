// SPDX-License-Identifier: AGPL-3.0-or-later

import { readFileSync } from "node:fs";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it } from "vitest";
import { BrandName, LoginLinks, Mark } from "./Brand";
import { applyBranding, brandName, deriveColors, maxLogoBytes, parseBrand, type Branding, type Colors } from "./branding";
import { BrandingSettingsCards } from "./BrandingSettings";
import i18n from "./i18n";
import en from "./locales/en";
import de from "./locales/de";
import { mockFetch } from "./test-utils";

const none: Branding = { name: "", color: "", supportUrl: "", imprintUrl: "", privacyUrl: "", hideDocs: false, logo: "" };
const acme: Branding = { ...none, name: "Acme", color: "#3355ff", supportUrl: "mailto:help@example.com", imprintUrl: "https://example.com/imprint" };

afterEach(() => act(() => applyBranding(none)));

describe("brand from index.html", () => {
  it("reads known text values only", () => {
    expect(parseBrand('{"name":"Acme","logo":5}')).toMatchObject({ name: "Acme", logo: "", hideDocs: false });
    expect(parseBrand('{"hideDocs":true}')).toMatchObject({ hideDocs: true });
    expect(parseBrand('{"hideDocs":"yes"}')).toMatchObject({ hideDocs: false });
    expect(parseBrand("{")).toMatchObject({ name: "" });
    expect(parseBrand(null)).toMatchObject({ name: "" });
  });
});

describe("colours", () => {
  it("match the server", () => {
    const want = JSON.parse(readFileSync("../internal/branding/testdata/colors.json", "utf8")) as Colors[];
    expect(want.length).toBeGreaterThan(5);
    for (const w of want) expect(deriveColors(w.brand)).toEqual(w);
  });
});

describe("applyBranding", () => {
  it("changes name, texts, links, colours and icon at once, and back", () => {
    render(
      <>
        <Mark />
        <BrandName />
        <LoginLinks />
      </>,
    );
    expect(screen.getByText("Hostashi")).toBeInTheDocument();
    expect(i18n.t("shell.brandHome")).toBe("Hostashi, overview");
    act(() => applyBranding({ ...acme, logo: "/api/branding/logo?v=1" }));
    expect(screen.getByText("Acme")).toBeInTheDocument();
    expect(i18n.t("shell.brandHome")).toBe("Acme, overview");
    expect(document.querySelector(".app-mark img")).toHaveAttribute("src", "/api/branding/logo?v=1");
    expect(document.getElementById("hostashi-theme")).toHaveAttribute("href", "/api/branding/theme.css?v=3355ff");
    expect(document.querySelector('link[rel="icon"]')).toHaveAttribute("href", "/api/branding/logo?v=1");
    expect(screen.getByRole("link", { name: "Support" })).toHaveAttribute("href", "mailto:help@example.com");
    expect(screen.queryByRole("link", { name: "Privacy" })).toBeNull();
    // The license link stays with an own brand.
    expect(screen.getByRole("link", { name: "Open-source licenses" })).toBeInTheDocument();
    act(() => applyBranding(none));
    expect(brandName()).toBe("Hostashi");
    expect(document.getElementById("hostashi-theme")).toBeNull();
    expect(document.querySelector('link[rel="icon"]')).toHaveAttribute("href", "/favicon.svg");
  });

  it("shows the first letter without a logo", () => {
    act(() => applyBranding(acme));
    render(<Mark />);
    expect(screen.getByText("A")).toBeInTheDocument();
  });
});

describe("texts", () => {
  // Areas for admins about the product itself, and the settings of the
  // brand. Everywhere else the name comes from {{brand}} (ADR-0104).
  const product = new Set(["server", "instance", "migrate", "mail", "audit", "profiles", "errors", "branding"]);
  it.each([
    ["en", en],
    ["de", de],
  ])("%s: agencies and users read the own name", (_, catalog) => {
    const hits = Object.entries(catalog).filter(([area, texts]) => !product.has(area) && JSON.stringify(texts).includes("Hostashi"));
    expect(hits.map(([area]) => area)).toEqual([]);
  });
});

describe("settings", () => {
  const url = "/api/v1/settings/branding";

  it("saves and shows the brand", async () => {
    const calls = mockFetch({ ["GET " + url]: { body: none }, ["PUT " + url]: { body: acme } });
    render(
      <>
        <BrandName />
        <BrandingSettingsCards />
      </>,
    );
    const save = await screen.findByRole("button", { name: "Save branding" });
    expect(save).toBeDisabled();
    await userEvent.type(screen.getByLabelText("Name"), "Acme");
    await userEvent.type(screen.getByLabelText("Accent colour"), "#3355ff");
    expect(screen.getByText(/is adjusted/)).toHaveTextContent("#3355ff is adjusted in these colour schemes: dark.");
    await userEvent.type(screen.getByLabelText("Support"), "mailto:help@example.com");
    await userEvent.type(screen.getByLabelText("Imprint"), "https://example.com/imprint");
    await userEvent.click(screen.getByRole("checkbox", { name: "Show the documentation link to users too" }));
    await userEvent.click(save);
    expect(await screen.findByText(/^Branding saved/)).toBeInTheDocument();
    expect(calls.at(-1)?.body).toEqual({ name: "Acme", color: "#3355ff", supportUrl: "mailto:help@example.com", imprintUrl: "https://example.com/imprint", privacyUrl: "", hideDocs: true });
    expect(screen.getByText("Acme")).toBeInTheDocument();
  });

  it("refuses bad values before sending", async () => {
    mockFetch({ ["GET " + url]: { body: none } });
    render(<BrandingSettingsCards />);
    await userEvent.type(await screen.findByLabelText("Accent colour"), "red");
    await userEvent.type(screen.getByLabelText("Support"), "javascript:alert(1)");
    await userEvent.type(screen.getByLabelText("Imprint"), "mailto:a@example.com");
    expect(screen.getByText(/#rrggbb/)).toBeInTheDocument();
    expect(screen.getAllByText(/^Enter an https/)).toHaveLength(2);
    expect(screen.getByRole("button", { name: "Save branding" })).toBeDisabled();
  });

  it("uploads and removes a logo and keeps unsaved fields", async () => {
    const calls = mockFetch({
      ["GET " + url]: { body: none },
      [`PUT ${url}/logo`]: { body: { ...none, logo: "/api/branding/logo?v=2" } },
      [`DELETE ${url}/logo`]: { body: none },
    });
    render(<BrandingSettingsCards />);
    await userEvent.type(await screen.findByLabelText("Name"), "Draft");
    await userEvent.upload(screen.getByLabelText("Logo file"), new File(["<svg/>"], "l.svg", { type: "image/svg+xml" }));
    expect(await screen.findByAltText("Logo on a dark background")).toHaveAttribute("src", "/api/branding/logo?v=2");
    expect(screen.getByLabelText("Name")).toHaveValue("Draft");
    await userEvent.click(screen.getByRole("button", { name: "Remove logo" }));
    expect(await screen.findByText("No own logo.")).toBeInTheDocument();
    const n = calls.length;
    await userEvent.upload(screen.getByLabelText("Logo file"), new File([new Uint8Array(maxLogoBytes + 1)], "l.png", { type: "image/png" }));
    expect(screen.getByText("The logo is larger than 512 KiB.")).toBeInTheDocument();
    expect(calls).toHaveLength(n);
  });

  it("explains a refused logo", async () => {
    mockFetch({ ["GET " + url]: { body: none }, [`PUT ${url}/logo`]: { status: 422, body: { error: { code: "logo_rejected", message: "x" } } } });
    render(<BrandingSettingsCards />);
    await userEvent.upload(await screen.findByLabelText("Logo file"), new File(["x"], "l.svg", { type: "image/svg+xml" }));
    expect(await screen.findByText(/without a DOCTYPE/)).toBeInTheDocument();
  });
});
