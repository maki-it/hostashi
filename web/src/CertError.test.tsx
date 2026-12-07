// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import "./i18n";
import { CertErrorNotice } from "./CertError";

const elsewhere =
  "acme: resolver: one or more domains had a problem: [example.de: invalid authorization: acme: error: 403 :: urn:ietf:params:acme:error:unauthorized :: 95.130.253.13: Invalid response from http://lewcl3.other-host.de/letsencrypt/well-known/acme-challenge/Q5ik: 404]";

describe("CertErrorNotice", () => {
  it("says what went wrong and folds the raw message away", () => {
    render(<CertErrorNotice error={elsewhere} />);
    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent("The last certificate attempt failed: the domain points to another server (95.130.253.13)");
    expect(alert).toHaveTextContent("got its answer from lewcl3.other-host.de, another server. Point the A and AAAA records of example.de to this server.");
    expect(alert).toHaveTextContent("Hostashi tries again within an hour.");
    const raw = screen.getByText(elsewhere);
    expect(raw.closest("details")).not.toHaveAttribute("open");
    expect(screen.getByRole("button", { name: "Copy the technical message" })).toBeInTheDocument();
  });

  it("falls back to the given domain and a plain hint", () => {
    render(<CertErrorNotice error="agent: write certificate: no space left on device" domain="example.de" tone="warn" retry={false} />);
    const status = screen.getByRole("status");
    expect(status).toHaveTextContent("The last certificate attempt failed: no certificate was issued");
    expect(status).toHaveTextContent("The technical message says more.");
    expect(status).not.toHaveTextContent("tries again");
  });
});
