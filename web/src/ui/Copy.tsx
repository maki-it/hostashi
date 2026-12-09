// SPDX-License-Identifier: AGPL-3.0-or-later

import { Check, Copy } from "@phosphor-icons/react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

/** copyText puts text on the clipboard; false where the browser refuses. */
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

/**
 * CopyButton copies a value and says "Copied" for a moment, also to screen
 * readers. Where the browser refuses, it asks to copy by hand.
 */
export function CopyButton({ text, label, icon = false }: { text: string; label: string; /** Only the icon, with label as tooltip: for field actions. */ icon?: boolean }) {
  const { t } = useTranslation();
  const [state, setState] = useState<"" | "copied" | "failed">("");
  useEffect(() => {
    if (state !== "copied") return;
    const t = setTimeout(() => setState(""), 2000);
    return () => clearTimeout(t);
  }, [state]);
  return (
    <span className="ui-copy-btn">
      <button
        type="button"
        className={icon ? "ui-icon-btn" : "ui-btn ui-btn-sm"}
        aria-label={label}
        {...(icon && { "data-tip": state === "copied" ? t("ui.copy.copied") : label })}
        onClick={() => void copyText(text).then((ok) => setState(ok ? "copied" : "failed"))}
      >
        {state === "copied" ? <Check size={icon ? 18 : 14} aria-hidden="true" /> : <Copy size={icon ? 18 : 14} aria-hidden="true" />}
        {!icon && (state === "copied" ? t("ui.copy.copied") : t("ui.copy.copy"))}
      </button>
      {state === "copied" && (
        <span role="status" className="ui-sr-only">
          {t("ui.copy.copied")}
        </span>
      )}
      {state === "failed" && (
        <span role="status" className="ui-hint">
          {t("ui.copy.byHand")}
        </span>
      )}
    </span>
  );
}

/**
 * CopyValue shows a value in code style with a copy button beside it. In a
 * list of facts the button is only an icon, like other field actions.
 */
export function CopyValue({ value, label, icon = false }: { value: string; label: string; icon?: boolean }) {
  return (
    <span className="ui-copy">
      <code>{value}</code>
      <CopyButton icon={icon} text={value} label={label} />
    </span>
  );
}
