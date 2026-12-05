---
title: Installations
description: How many Hostashi servers fetch updates, estimated from the apt requests to get.hostashi.com.
robots: noindex, nofollow
hide:
  - navigation
  - toc
  - footer
---

<!-- SPDX-License-Identifier: CC-BY-4.0 -->

<div class="hs-stats__thanks" markdown>
<p class="hs-stats__thanks-title">Thank you for running Hostashi.</p>
<p>Every server counted here is one that someone trusts Hostashi with. That is what keeps this project going.</p>
</div>

# Installations

<!-- How the numbers are counted: docs/adr/0091-counting-installations-from-apt-requests.md (ADR-0091 and addendum 1). -->

Estimated from the requests to get.hostashi.com. Every Hostashi server runs `apt update` once a day, so the number of addresses that fetched the package list on a day estimates the active servers. Servers behind one address count once, a server with changing addresses can count twice, and a server that was off is missing. The numbers are updated every hour; today's value grows until midnight. No addresses are stored, only these counts.

<div id="hs-stats" class="hs-stats" data-src="data/stats.json" markdown>
<p class="hs-stats__state">Loading…</p>
</div>

<script src="../javascripts/stats.js" defer></script>
