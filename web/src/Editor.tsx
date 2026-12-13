// SPDX-License-Identifier: AGPL-3.0-or-later

// The editor dialog of the file manager (ADR-0040): one text file up to
// 1 MiB in CodeMirror, saved with the version it was opened with. Closing
// with unsaved changes asks first; leaving the page triggers the browser's
// own warning. Footer buttons are labelled; icons are for toolbars.

import { ArrowsIn, ArrowsOut, Image as ImageIcon, MagnifyingGlass, X } from "@phosphor-icons/react";
import { useCallback, useEffect, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import type { TFunction } from "i18next";

import { createEditor, language, type EditorHandle } from "./codemirror";
import { downloadUrl, fileVersion, parentPath, filesMessage, maxEditBytes, saveFile, type FileEntry } from "./files";
import { ApiError } from "./api";
import { sniffImage } from "./image";
import { Badge, Button, IconButton, Notice } from "./ui";

type Props = {
  site: string;
  /** The file's path in the home. */
  path: string;
  entry: FileEntry;
  onClose: () => void;
  /** Called after each save, with the saved entry. */
  onSaved: (e: FileEntry) => void;
  /** Called instead of an error when the file turns out to be an image. */
  onImage?: () => void;
  /** Switches to the image preview; offered for SVG, which is an image too. */
  onPreview?: (() => void) | undefined;
};

type Loaded = { text: string; version: string; crlf: boolean; bom: boolean };

const wrapKey = "hostashi.editor.wrap";
const fullKey = "hostashi.editor.full";

function readFlag(key: string): boolean {
  try {
    return localStorage.getItem(key) === "1";
  } catch {
    return false;
  }
}

function storeFlag(key: string, on: boolean) {
  try {
    localStorage.setItem(key, on ? "1" : "0");
  } catch {
    // The setting is a convenience; without storage it lasts until reload.
  }
}

/** loadText fetches a file and decodes it as UTF-8, or explains why not. */
export async function loadText(site: string, path: string): Promise<Loaded> {
  const res = await fetch(downloadUrl(site, path), { credentials: "same-origin", headers: { Accept: "application/octet-stream" } });
  if (!res.ok) {
    let code = "http_" + String(res.status);
    let message = res.statusText;
    try {
      const b = (await res.json()) as { error?: { code?: string; message?: string } };
      code = b.error?.code ?? code;
      message = b.error?.message ?? message;
    } catch {
      // not JSON
    }
    throw new ApiError(res.status, code, message);
  }
  const buf = new Uint8Array(await res.arrayBuffer());
  if (buf.length > maxEditBytes) throw new ApiError(413, "files_too_large", "files: larger than 1 MiB; download it instead");
  let text: string | null = null;
  try {
    text = new TextDecoder("utf-8", { fatal: true }).decode(buf);
  } catch {
    // not UTF-8, see below
  }
  if (text === null || text.includes("\0")) {
    // An image with a name that does not say so, such as "logo".
    if (sniffImage(buf) !== "") throw new ApiError(422, "files_image", "an image");
    throw new ApiError(422, "files_not_text", "not UTF-8 text");
  }
  const bom = buf[0] === 0xef && buf[1] === 0xbb && buf[2] === 0xbf;
  return { text, version: res.headers.get("X-Hostashi-Version") ?? "", crlf: text.includes("\r\n"), bom };
}

// CodeMirror's phrases (the search bar) and their keys in the catalog.
const phraseKeys = {
  Find: "find",
  Replace: "replace",
  next: "next",
  previous: "previous",
  all: "all",
  "match case": "matchCase",
  regexp: "regexp",
  "by word": "byWord",
  replace: "replaceOne",
  "replace all": "replaceAll",
  close: "close",
  "current match": "currentMatch",
  "on line": "onLine",
  "replaced $ matches": "replacedMatches",
  "replaced match on line $": "replacedOnLine",
} as const;

function editorPhrases(t: TFunction): Record<string, string> {
  return Object.fromEntries(Object.entries(phraseKeys).map(([phrase, key]) => [phrase, t(`files.editor.phrases.${key}`)]));
}

export default function EditorDialog({ site, path, entry, onClose, onSaved, onImage, onPreview }: Props) {
  const { t } = useTranslation();
  const dialog = useRef<HTMLDialogElement>(null);
  const host = useRef<HTMLDivElement>(null);
  const editor = useRef<EditorHandle | null>(null);
  const [loaded, setLoaded] = useState<Loaded | null>(null);
  const [loadError, setLoadError] = useState("");
  const [original, setOriginal] = useState("");
  const [doc, setDoc] = useState("");
  const [cursor, setCursor] = useState({ line: 1, col: 1 });
  const [wrap, setWrap] = useState(() => readFlag(wrapKey));
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState("");
  const [asking, setAsking] = useState(false);
  // What happens once the question about unsaved changes is answered:
  // closing, or switching to the preview.
  const leave = useRef<() => void>(onClose);
  const [saved, setSaved] = useState(false);
  const [full, setFull] = useState(() => readFlag(fullKey));

  const dirty = loaded !== null && doc !== original;
  const lang = language(entry.name).label;
  const langLabel = lang === "Plain text" ? t("files.editor.plain") : lang;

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

  useEffect(() => {
    let live = true;
    loadText(site, path).then(
      (l) => {
        if (!live) return;
        setLoaded(l);
        setOriginal(l.text.replace(/\r\n/g, "\n"));
        setDoc(l.text.replace(/\r\n/g, "\n"));
      },
      (err: unknown) => {
        if (!live) return;
        const code = err instanceof ApiError ? err.code : "";
        if (code === "files_image" && onImage) {
          onImage();
          return;
        }
        setLoadError(code === "files_not_text" || code === "files_image" ? t("files.editor.notText") : code === "files_too_large" ? t("files.editor.tooLarge") : filesMessage(err));
      },
    );
    return () => {
      live = false;
    };
  }, [site, path]);

  // The save callback changes with every keystroke; the editor calls it
  // through a ref so that it is not rebuilt.
  const save = useCallback(async (): Promise<boolean> => {
    if (!loaded || saving) return false;
    const current = editor.current?.view.state.doc.toString() ?? doc;
    setSaving(true);
    setSaveError("");
    try {
      let body = loaded.crlf ? current.replace(/\n/g, "\r\n") : current;
      if (loaded.bom && !body.startsWith("﻿")) body = "﻿" + body;
      const e = await saveFile(site, path, body, loaded.version);
      setLoaded({ ...loaded, version: fileVersion(e) });
      setOriginal(current);
      setSaved(true);
      // The save button turns inactive; keep typing where it was.
      editor.current?.view.focus();
      onSaved(e);
      return true;
    } catch (err) {
      setSaveError(
        err instanceof ApiError && err.code === "files_changed"
          ? t("files.editor.changed")
          : filesMessage(err),
      );
      return false;
    } finally {
      setSaving(false);
    }
  }, [loaded, saving, doc, site, path, onSaved, t]);
  const saveRef = useRef(save);
  saveRef.current = save;

  useEffect(() => {
    if (!loaded || !host.current || editor.current) return;
    editor.current = createEditor({
      parent: host.current,
      doc: loaded.text.replace(/\r\n/g, "\n"),
      name: entry.name,
      wrap,
      label: t("files.editor.content", { name: entry.name }),
      phrases: editorPhrases(t),
      onChange: (d) => {
        setDoc(d);
        setSaved(false);
      },
      onCursor: (line, col) => setCursor({ line, col }),
    });
    editor.current.view.focus();
    return () => {
      editor.current?.destroy();
      editor.current = null;
    };
    // The editor is built once per loaded file; wrapping is switched below.
  }, [loaded !== null]);

  useEffect(() => {
    editor.current?.setWrap(wrap);
    storeFlag(wrapKey, wrap);
  }, [wrap]);

  // Ctrl/Cmd+S saves wherever the focus is while the editor is open, and
  // never opens the browser's own "Save page" dialog.
  const dirtyRef = useRef(dirty);
  dirtyRef.current = dirty;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === "s") {
        e.preventDefault();
        if (dirtyRef.current) void saveRef.current();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  // Leaving or reloading the page with unsaved changes: the browser asks.
  useEffect(() => {
    if (!dirty) return;
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault();
    };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);

  useEffect(() => storeFlag(fullKey, full), [full]);

  const folder = parentPath(path);

  const requestLeave = (then: () => void) => {
    leave.current = then;
    if (dirty) setAsking(true);
    else then();
  };
  const requestClose = () => requestLeave(onClose);

  return (
    <dialog
      ref={dialog}
      className="ui-editor"
      data-full={full}
      aria-labelledby="editor-title"
      onCancel={(e) => {
        // Esc: never close with unsaved changes without asking.
        e.preventDefault();
        if (asking) setAsking(false);
        else requestClose();
      }}
      onClick={(e) => {
        if (e.target === dialog.current) requestClose();
      }}
    >
      <div className="ui-editor-head">
        <div className="ui-editor-title">
          <h2 id="editor-title" className="ui-flush">
            {entry.name}
          </h2>
          {folder !== "" && (
            <span className="ui-hint">
              <Trans i18nKey="files.editor.in" values={{ folder }} components={{ code: <span className="ui-mono" /> }} />
            </span>
          )}
        </div>
        <div className="ui-row ui-nowrap" role="toolbar" aria-label={t("files.editor.toolbar")}>
          <IconButton
            label={t("files.editor.search")}
            tipBelow
            disabled={loaded === null}
            icon={<MagnifyingGlass size={18} aria-hidden="true" />}
            onClick={() => editor.current?.openSearch()}
          />
          <IconButton
            label={full ? t("files.editor.smaller") : t("files.editor.full")}
            tipBelow
            icon={full ? <ArrowsIn size={18} aria-hidden="true" /> : <ArrowsOut size={18} aria-hidden="true" />}
            onClick={() => setFull((f) => !f)}
          />
          <IconButton label={t("files.editor.close")} tipBelow icon={<X size={18} aria-hidden="true" />} onClick={requestClose} />
        </div>
      </div>
      <div className="ui-editor-body">
        {loadError ? (
          <div className="ui-card-body">
            <Notice tone="err" title={loadError} />
          </div>
        ) : loaded === null ? (
          <p className="ui-card-body" aria-busy="true">
            {t("files.loading")}
          </p>
        ) : (
          <div ref={host} className="ui-editor-host" />
        )}
      </div>
      {asking && (
        <div className="ui-editor-ask" role="alertdialog" aria-labelledby="editor-ask">
          <strong id="editor-ask">{t("files.editor.askTitle")}</strong>
          <span className="ui-hint">{t("files.editor.askText", { name: entry.name })}</span>
          <div className="ui-row">
            <Button
              autoFocus
              onClick={() => {
                setAsking(false);
                editor.current?.view.focus();
              }}
            >
              {t("files.editor.keep")}
            </Button>
            <Button
              variant="primary"
              disabled={saving}
              onClick={() =>
                void save().then((ok) => {
                  if (ok) leave.current();
                  else setAsking(false);
                })
              }
            >
              {t("files.editor.saveClose")}
            </Button>
            <Button variant="danger" onClick={() => leave.current()}>
              {t("files.editor.discard")}
            </Button>
          </div>
        </div>
      )}
      {saveError && (
        <div className="ui-editor-error">
          <Notice tone="err" title={saveError} />
        </div>
      )}
      <div className="ui-editor-foot">
        <div className="ui-editor-status" aria-live="polite">
          {loaded && (
            <>
              <span>{t("files.editor.position", { line: cursor.line, col: cursor.col })}</span>
              <span>{loaded.bom ? t("files.editor.bom") : "UTF-8"}</span>
              <span>{loaded.crlf ? "CRLF" : "LF"}</span>
              <span>{langLabel}</span>
              {dirty ? <Badge tone="warn">{t("files.editor.unsaved")}</Badge> : saved && <Badge tone="ok">{t("files.editor.saved")}</Badge>}
            </>
          )}
        </div>
        <label className="ui-check">
          <input type="checkbox" checked={wrap} onChange={(e) => setWrap(e.target.checked)} />
          {t("files.editor.wrap")}
        </label>
        <div className="ui-row">
          {onPreview && (
            <Button icon={<ImageIcon size={16} aria-hidden="true" />} onClick={() => requestLeave(onPreview)}>
              {t("files.editor.preview")}
            </Button>
          )}
          <Button onClick={requestClose}>{t("files.editor.close")}</Button>
          <Button variant="primary" disabled={!dirty || saving} onClick={() => void save()}>
            {saving ? t("files.editor.saving") : t("files.editor.save")}

          </Button>
        </div>
      </div>
    </dialog>
  );
}
