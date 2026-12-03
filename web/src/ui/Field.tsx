// SPDX-License-Identifier: AGPL-3.0-or-later

import { cloneElement, useId, type ReactElement, type ReactNode } from "react";

type ControlProps = {
  id?: string;
  "aria-describedby"?: string;
  "aria-invalid"?: boolean;
};

type FieldProps = {
  label: ReactNode;
  hint?: ReactNode;
  error?: string;
  /**
   * Icon buttons that work on this field's value (copy, format, add my
   * address). They sit inside the field at the right, so the space below
   * the field stays for the form's own buttons.
   */
  actions?: ReactNode;
  /** One input, select or textarea; the field wires id, hint and error to it. */
  children: ReactElement<ControlProps>;
};

/** A label above one control, with an optional hint and error below. */
export function Field({ label, hint, error, actions, children }: FieldProps) {
  const base = useId();
  const id = children.props.id ?? `${base}-control`;
  const hintId = hint !== undefined ? `${base}-hint` : undefined;
  const errorId = error !== undefined ? `${base}-error` : undefined;
  const describedBy = [hintId, errorId].filter(Boolean).join(" ");
  const control = cloneElement(children, {
    id,
    ...(describedBy !== "" && { "aria-describedby": describedBy }),
    ...(error !== undefined && { "aria-invalid": true }),
  });
  return (
    <div className="ui-field">
      <label htmlFor={id}>{label}</label>
      {actions !== undefined ? (
        <div className="ui-field-control">
          {control}
          <div className="ui-field-actions">{actions}</div>
        </div>
      ) : (
        control
      )}
      {hint !== undefined && (
        <p className="ui-hint" id={hintId}>
          {hint}
        </p>
      )}
      {error !== undefined && (
        <p className="ui-error" id={errorId}>
          {error}
        </p>
      )}
    </div>
  );
}

type CodeBlockProps = {
  /** Accessible name of the block. */
  label: string;
  /** A visible heading above the block. */
  heading?: ReactNode;
  actions?: ReactNode;
  scroll?: boolean;
  children: ReactNode;
};

/** A command or piece of configuration to read or copy, with its icon actions inside it at the right. */
export function CodeBlock({ label, heading, actions, scroll = false, children }: CodeBlockProps) {
  const pre = (
    <pre className={scroll ? "ui-code ui-code-scroll" : "ui-code"} aria-label={label}>
      {children}
    </pre>
  );
  return (
    <div className="ui-field">
      {heading !== undefined && <span className="ui-field-label">{heading}</span>}
      {actions !== undefined ? (
        <div className="ui-field-control">
          {pre}
          <div className="ui-field-actions">{actions}</div>
        </div>
      ) : (
        pre
      )}
    </div>
  );
}
