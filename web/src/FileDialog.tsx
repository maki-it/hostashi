// SPDX-License-Identifier: AGPL-3.0-or-later

// The modal window of the file manager's editor and image preview
// (ADR-0040). Both render inside it; switching between them for one file
// keeps the window open, so it neither closes nor jumps. Each part tells
// the window what Esc and a click beside it do, and whether it fills the
// screen. A part rendered on its own (in tests) brings its own window.

import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react";

/** The bytes of a file as last loaded or saved, with their version. Passed
 *  on when switching, so the other part does not load the file again. */
export type FileBytes = { buf: Uint8Array; version: string };

type Shell = {
  /** Called for Esc and for a click on the backdrop. */
  onDismiss: { current: () => void };
  setFull: (full: boolean) => void;
  labelId: string;
};

const ShellContext = createContext<Shell | null>(null);

/** useFileDialog is the window a part renders in. */
export function useFileDialog(): Shell {
  const s = useContext(ShellContext);
  if (!s) throw new Error("useFileDialog outside FileDialog");
  return s;
}

/** FileDialog opens a modal window for its children until it unmounts. */
export function FileDialog({ children, onDismiss }: { children: ReactNode; onDismiss?: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [full, setFull] = useState(false);
  const dismiss = useRef<() => void>(onDismiss ?? (() => undefined));
  const shell = useRef<Shell>({ onDismiss: dismiss, setFull, labelId: "file-dialog-title" });

  // Opens as a modal: the page behind it is inert, so the site's tabs
  // cannot be switched while it is open.
  useEffect(() => {
    const d = dialog.current;
    if (!d) return;
    if (typeof d.showModal === "function") d.showModal();
    else d.setAttribute("open", "");
    return () => {
      if (typeof d.close === "function") d.close();
    };
  }, []);

  return (
    <dialog
      ref={dialog}
      className="ui-editor"
      data-full={full}
      aria-labelledby={shell.current.labelId}
      onCancel={(e) => {
        e.preventDefault();
        dismiss.current();
      }}
      onClick={(e) => {
        if (e.target === dialog.current) dismiss.current();
      }}
    >
      <ShellContext.Provider value={shell.current}>{children}</ShellContext.Provider>
    </dialog>
  );
}

/** InFileDialog renders a part in the surrounding window, or in its own. */
export function InFileDialog({ children }: { children: ReactNode }) {
  return useContext(ShellContext) ? <>{children}</> : <FileDialog>{children}</FileDialog>;
}
