// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Language selector (ADR-0093): open the same page in the other language.
// English is served from /, German from /de/ with the same paths. The
// theme's own handler cannot keep the page when one language sits at the
// site root, so this one runs first. If the page does not exist in the
// other language (API reference, English-only pages), it opens that
// language's start page. Event delegation, so it keeps working with the
// theme's instant navigation. No third-party code.
(function () {
  "use strict";
  var DE = "/de/";

  function counterpart(path, lang) {
    var inDe = path === "/de" || path.indexOf(DE) === 0;
    if (lang === "de") return inDe ? path : DE + path.replace(/^\//, "");
    return inDe ? "/" + path.slice(DE.length) : path;
  }

  document.addEventListener("click", function (event) {
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.button !== 0) return;
    var link = event.target instanceof Element && event.target.closest("a.md-select__link[hreflang]");
    if (!link) return;
    event.preventDefault();
    event.stopPropagation();
    var lang = link.getAttribute("hreflang");
    var target = counterpart(location.pathname, lang);
    var fallback = link.getAttribute("href");
    if (target === location.pathname) return;
    fetch(target, { method: "HEAD" })
      .then(function (res) { location.href = (res.ok ? target : fallback) + location.hash; })
      .catch(function () { location.href = fallback; });
  }, true);
})();
