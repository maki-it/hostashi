// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Click a screenshot on the start page or in the docs to see it large; click again or press Esc
// to close. One <dialog> for the whole site, event delegation so it keeps
// working with the theme's instant navigation. No third-party code.
(function () {
  "use strict";
  var dialog = null;

  function ensureDialog() {
    if (dialog) return dialog;
    dialog = document.createElement("dialog");
    dialog.className = "hs-lightbox";
    dialog.setAttribute("aria-label", "Enlarged image");
    var img = document.createElement("img");
    dialog.appendChild(img);
    dialog.addEventListener("click", function () { dialog.close(); });
    dialog.addEventListener("close", function () { img.removeAttribute("src"); });
    document.body.appendChild(dialog);
    return dialog;
  }

  function zoomable(el) {
    return el instanceof HTMLImageElement &&
      el.closest(".md-content .md-typeset") !== null &&
      el.closest("a") === null;
  }

  document.addEventListener("click", function (ev) {
    var el = ev.target;
    if (!zoomable(el)) return;
    ev.preventDefault();
    var d = ensureDialog();
    var img = d.querySelector("img");
    img.src = el.dataset.full || el.currentSrc || el.src;
    img.alt = el.alt;
    d.showModal();
  });
})();
