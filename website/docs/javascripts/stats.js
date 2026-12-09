// SPDX-License-Identifier: AGPL-3.0-or-later
//
// hostashi.com/stats/ (ADR-0091 addendum 1): reads stats.json, which
// tools/apt-stats writes once a day on the server, and draws it as inline
// SVG. No chart library, nothing loaded from another host.
//
// stats.json: {"generated": "...", "days": [{"day": "YYYY-MM-DD",
//   "servers": n, "installs": n, "debs": {"1.25.0": n}, "apt": {"3.0.3": n}}],
//   "today": {same fields, the current day so far, optional}}
(function () {
  "use strict";

  var SVG = "http://www.w3.org/2000/svg";
  // Categorical slots in fixed order (light, dark); validated against the
  // site's surfaces. Older versions fold into one neutral slot.
  var SLOTS = [
    ["#257de0", "#338ced"],
    ["#f47230", "#e76624"],
    ["#00b894", "#00a888"],
    ["#f2a600", "#d28e05"],
  ];
  var OTHER = ["#9a9a94", "#7d8a84"];
  var DAYS = 90;

  function dark() {
    return document.body.getAttribute("data-md-color-scheme") === "slate";
  }
  function slot(pair) { return pair[dark() ? 1 : 0]; }
  function el(name, attrs, parent) {
    var e = document.createElementNS(SVG, name);
    for (var k in attrs) e.setAttribute(k, attrs[k]);
    if (parent) parent.appendChild(e);
    return e;
  }
  function html(tag, cls, text, parent) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    if (parent) parent.appendChild(e);
    return e;
  }
  function cmpVersion(a, b) {
    var x = a.split("."), y = b.split(".");
    for (var i = 0; i < 3; i++) {
      var d = (parseInt(x[i], 10) || 0) - (parseInt(y[i], 10) || 0);
      if (d) return d;
    }
    return 0;
  }
  function sum(obj) {
    var n = 0;
    for (var k in obj) n += obj[k];
    return n;
  }
  // A maximum that four grid steps divide into whole numbers.
  function niceMax(v) {
    var c = [4, 8, 12, 16, 20];
    for (var p = 1; ; p *= 10) {
      for (var i = 0; i < c.length; i++) if (c[i] * p >= v) return c[i] * p;
      c = [2, 3, 4, 5, 6, 8, 10].map(function (k) { return k * 2; });
    }
  }
  function shortDay(d) {
    var p = d.split("-");
    return parseInt(p[2], 10) + "." + parseInt(p[1], 10) + ".";
  }

  // One chart frame: a y axis from 0 to max with four grid lines and the
  // first and last day on the x axis. Returns the plot geometry.
  function frame(box, days, max, title) {
    var fig = html("figure", "hs-stats__chart", undefined, box);
    html("figcaption", "", title, fig);
    // The SVG is as wide as its box, so text keeps its size on a phone;
    // narrow boxes get a lower chart, so less scrolling.
    var W = Math.max(300, Math.round(box.clientWidth || 720)), H = W < 560 ? 180 : 240, L = 36, R = 8, T = 8, B = 24;
    var svg = el("svg", { viewBox: "0 0 " + W + " " + H, role: "img", "aria-label": title }, fig);
    var g = { svg: svg, fig: fig, x0: L, x1: W - R, y0: H - B, y1: T, W: W, H: H };
    g.y = function (v) { return g.y0 - (v / max) * (g.y0 - g.y1); };
    g.step = (g.x1 - g.x0) / days.length;
    g.x = function (i) { return g.x0 + g.step * (i + 0.5); };
    for (var t = 0; t <= 4; t++) {
      var v = (max / 4) * t, y = g.y(v);
      el("line", { x1: g.x0, x2: g.x1, y1: y, y2: y, class: t ? "hs-stats__grid" : "hs-stats__axis" }, svg);
      el("text", { x: g.x0 - 6, y: y + 4, "text-anchor": "end", class: "hs-stats__tick" }, svg).textContent = Math.round(v);
    }
    if (days.length) {
      if (days.length === 1) {
        el("text", { x: g.x(0), y: H - 6, "text-anchor": "middle", class: "hs-stats__tick" }, svg).textContent = shortDay(days[0].day);
      } else {
        el("text", { x: g.x(0), y: H - 6, "text-anchor": "start", class: "hs-stats__tick" }, svg).textContent = shortDay(days[0].day);
        el("text", { x: g.x(days.length - 1), y: H - 6, "text-anchor": "end", class: "hs-stats__tick" }, svg).textContent = shortDay(days[days.length - 1].day);
      }
    }
    return g;
  }

  // Tooltip that follows the hovered day; hit targets are full-height columns.
  function hover(g, days, text, guide) {
    var tip = html("div", "hs-stats__tip", undefined, g.fig);
    tip.hidden = true;
    var line = guide ? el("line", { y1: g.y1, y2: g.y0, class: "hs-stats__guide", visibility: "hidden" }, g.svg) : null;
    days.forEach(function (d, i) {
      var r = el("rect", { x: g.x0 + g.step * i, y: g.y1, width: g.step, height: g.y0 - g.y1, fill: "transparent" }, g.svg);
      r.addEventListener("pointerenter", function () {
        tip.textContent = "";
        html("strong", "", d.day, tip);
        text(d).forEach(function (l) { html("div", "", l, tip); });
        tip.hidden = false;
        var px = (g.x(i) / g.W) * 100;
        tip.style.left = Math.min(Math.max(px, 12), 88) + "%";
        if (line) { line.setAttribute("x1", g.x(i)); line.setAttribute("x2", g.x(i)); line.setAttribute("visibility", "visible"); }
      });
    });
    g.svg.addEventListener("pointerleave", function () {
      tip.hidden = true;
      if (line) line.setAttribute("visibility", "hidden");
    });
  }

  // One line per series. It ends at the last full day; the current day so
  // far follows as a dashed segment to a hollow dot, because it grows until
  // midnight.
  function line(g, days, today, key, color) {
    if (days.length) {
      var pts = days.map(function (d, i) { return g.x(i) + "," + g.y(d[key]); }).join(" ");
      el("polyline", { points: pts, fill: "none", stroke: color, "stroke-width": 2, "stroke-linejoin": "round", "stroke-linecap": "round" }, g.svg);
      var last = days[days.length - 1];
      el("circle", { cx: g.x(days.length - 1), cy: g.y(last[key]), r: 4, fill: color, class: "hs-stats__dot" }, g.svg);
    }
    if (today) {
      var i = days.length;
      if (days.length) {
        el("line", { x1: g.x(i - 1), y1: g.y(days[days.length - 1][key]), x2: g.x(i), y2: g.y(today[key]), stroke: color, "stroke-width": 2, "stroke-dasharray": "4 4", "stroke-linecap": "round" }, g.svg);
      }
      el("circle", { cx: g.x(i), cy: g.y(today[key]), r: 4, fill: "var(--md-default-bg-color)", stroke: color, "stroke-width": 2, class: "hs-stats__dot" }, g.svg);
    }
  }

  function legend(fig, items) {
    var ul = html("ul", "hs-stats__legend", undefined, fig);
    items.forEach(function (it) {
      var li = html("li", "", undefined, ul);
      html("span", "hs-stats__swatch", undefined, li).style.background = it[1];
      html("span", "", it[0], li);
    });
  }

  function plural(n, one, many) { return n + " " + (n === 1 ? one : many); }

  // Active servers and install script downloads share one axis: both are
  // small counts per day, and side by side they show how installs turn
  // into running servers.
  function serversChart(box, days, today) {
    var slots = today ? days.concat([today]) : days;
    var max = niceMax(Math.max.apply(null, slots.map(function (d) { return Math.max(d.servers, d.installs); }).concat([1])));
    var g = frame(box, slots, max, "Active servers and install script downloads per day");
    // Green, not the second slot: orange already means a version in the
    // package chart below.
    var servers = slot(SLOTS[0]), installs = slot(SLOTS[2]);
    // Installs first, so the server line stays on top where both meet.
    line(g, days, today, "installs", installs);
    line(g, days, today, "servers", servers);
    legend(g.fig, [["Active servers", servers], ["Install script downloads", installs]]);
    hover(g, slots, function (d) {
      var lines = [plural(d.servers, "server", "servers"), plural(d.installs, "install script download", "install script downloads")];
      if (d === today) lines.unshift("So far today, still rising");
      return lines;
    }, true);
  }

  function debsChart(box, days) {
    var all = {};
    days.forEach(function (d) { for (var v in d.debs) all[v] = true; });
    var versions = Object.keys(all).sort(cmpVersion).reverse();
    var shown = versions.slice(0, SLOTS.length);
    // Colour follows the version: newest first, in fixed slot order.
    var color = {};
    shown.forEach(function (v, i) { color[v] = slot(SLOTS[i]); });
    var series = shown.concat(versions.length > shown.length ? ["older"] : []);
    var totals = days.map(function (d) { return sum(d.debs); });
    var max = niceMax(Math.max.apply(null, totals.concat([1])));
    var g = frame(box, days, max, "Package downloads per day, by version (new installs and upgrades)");
    var bw = Math.max(2, Math.min(18, g.step - 2));
    days.forEach(function (d, i) {
      var y = g.y0;
      series.forEach(function (v) {
        var n = v === "older"
          ? versions.slice(shown.length).reduce(function (a, k) { return a + (d.debs[k] || 0); }, 0)
          : d.debs[v] || 0;
        if (!n) return;
        var h = g.y0 - g.y(n);
        // 2px surface gap between stacked segments.
        el("rect", { x: g.x(i) - bw / 2, y: y - h + 1, width: bw, height: Math.max(h - 2, 1), rx: 2, fill: v === "older" ? slot(OTHER) : color[v] }, g.svg);
        y -= h;
      });
    });
    legend(g.fig, series.map(function (v) {
      return [v === "older" ? "Older" : v, v === "older" ? slot(OTHER) : color[v]];
    }));
    hover(g, days, function (d) {
      var lines = Object.keys(d.debs).sort(cmpVersion).reverse().map(function (v) { return v + ": " + d.debs[v]; });
      return lines.length ? lines : ["No downloads"];
    }, false);
  }

  // Short labels, so two tiles fit side by side on a phone; the title
  // attribute keeps the longer explanation.
  function tiles(box, days, today) {
    var items = [];
    if (today) items.push([today.servers, "Today so far", "Servers so far today, rising until midnight"]);
    if (days.length) {
      var last = days[days.length - 1];
      var week = days.slice(-7);
      var month = days.slice(-30);
      var avg = Math.round(week.reduce(function (a, d) { return a + d.servers; }, 0) / week.length);
      items.push(
        [last.servers, "Servers on " + shortDay(last.day), "Active servers on " + last.day],
        [avg, week.length + "-day average", "Average active servers of the last " + week.length + " days"],
        [month.reduce(function (a, d) { return a + d.installs; }, 0), "Installer, " + month.length + " d", "Install script downloads, last " + month.length + " days"],
        [month.reduce(function (a, d) { return a + sum(d.debs); }, 0), "Packages, " + month.length + " d", "Package downloads, last " + month.length + " days"]
      );
    }
    var row = html("div", "hs-stats__tiles", undefined, box);
    items.forEach(function (it) {
      var t = html("div", "hs-stats__tile", undefined, row);
      t.title = it[2];
      html("div", "hs-stats__value", String(it[0]), t);
      html("div", "hs-stats__label", it[1], t);
    });
  }

  function aptTable(box, days) {
    var last = days[days.length - 1];
    html("h2", "", "apt versions on " + last.day, box);
    html("p", "", "The apt version in the request's user agent hints at the distribution: Debian 13 and Ubuntu 26.04 ship different ones.", box);
    var t = html("table", "", undefined, box);
    var head = html("tr", "", undefined, html("thead", "", undefined, t));
    html("th", "", "apt", head);
    html("th", "", "Servers", head);
    var body = html("tbody", "", undefined, t);
    Object.keys(last.apt).sort(function (a, b) { return last.apt[b] - last.apt[a]; }).forEach(function (v) {
      var r = html("tr", "", undefined, body);
      html("td", "", v === "other" ? "other client" : v, r);
      html("td", "", String(last.apt[v]), r);
    });
  }

  function dayTable(box, days) {
    var det = html("details", "hs-stats__days", undefined, box);
    html("summary", "", "All days as a table", det);
    var t = html("table", "", undefined, det);
    var head = html("tr", "", undefined, html("thead", "", undefined, t));
    ["Day", "Servers", "Install script", "Packages"].forEach(function (h) { html("th", "", h, head); });
    var body = html("tbody", "", undefined, t);
    days.slice().reverse().forEach(function (d) {
      var r = html("tr", "", undefined, body);
      html("td", "", d.day, r);
      html("td", "", String(d.servers), r);
      html("td", "", String(d.installs), r);
      var v = Object.keys(d.debs).sort(cmpVersion).reverse().map(function (k) { return k + ": " + d.debs[k]; }).join(", ");
      html("td", "", v || "–", r);
    });
  }

  function render(box, data) {
    var days = (data.days || []).slice(-DAYS);
    var today = data.today && data.today.day ? data.today : null;
    box.textContent = "";
    if (!days.length && !today) {
      html("p", "hs-stats__state", "No data yet. The first numbers appear within the hour after the counter starts.", box);
      return;
    }
    tiles(box, days, today);
    serversChart(box, days, today);
    if (!days.length) {
      html("p", "hs-stats__state", "The first full day appears after midnight.", box);
    } else {
      debsChart(box, days);
      aptTable(box, days);
      dayTable(box, days);
    }
    if (data.generated) html("p", "hs-stats__note", "Updated " + data.generated + ".", box);
  }

  function start() {
    var box = document.getElementById("hs-stats");
    if (!box || box.dataset.loaded) return;
    box.dataset.loaded = "1";
    fetch(box.getAttribute("data-src"), { cache: "no-store" })
      .then(function (r) {
        if (r.status === 404) return { days: [] };
        if (!r.ok) throw new Error("HTTP " + r.status);
        return r.json();
      })
      .then(function (data) {
        box._data = data;
        render(box, data);
      })
      .catch(function (e) {
        box.textContent = "";
        html("p", "hs-stats__state", "Could not load the numbers (" + e.message + ").", box);
      });
    // Redraw in the other colour scheme.
    new MutationObserver(function () {
      if (box._data) render(box, box._data);
    }).observe(document.body, { attributes: true, attributeFilter: ["data-md-color-scheme"] });
  }

  if (window.document$ && window.document$.subscribe) window.document$.subscribe(start);
  else if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", start);
  else start();
})();
