// SPDX-License-Identifier: AGPL-3.0-or-later

// The image preview of the file manager (ADR-0040). It loads the file
// through the same download address as the editor, checks the first bytes
// (image.ts) and shows the picture from a blob: address in an <img>
// element only, which keeps scripts in an SVG from running.

import { DownloadSimple, NotePencil, X } from "@phosphor-icons/react";
import { useEffect, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";

import { ApiError } from "./api";
import { downloadUrl, filesMessage, formatSize, parentPath, type FileEntry } from "./files";
import { maxPreviewBytes, sniffImage } from "./image";
import { Button, IconButton, Notice } from "./ui";

type Props = {
  site: string;
  /** The file's path in the home. */
  path: string;
  entry: FileEntry;
  onClose: () => void;
  /** Opens the file in the editor; offered for SVG, which is text. */
  onEdit?: (() => void) | undefined;
};

type Loaded = { url: string; type: string; size: number };

// Short names of the types for the status line.
const typeLabel: Record<string, string> = {
  "image/png": "PNG",
  "image/jpeg": "JPEG",
  "image/gif": "GIF",
  "image/webp": "WebP",
  "image/avif": "AVIF",
  "image/bmp": "BMP",
  "image/x-icon": "ICO",
  "image/svg+xml": "SVG",
};

/** loadImage fetches a file and returns a blob: address of it with the
 *  type found in its bytes, or explains why it cannot be shown. */
export async function loadImage(site: string, path: string): Promise<Loaded> {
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
  if (buf.length > maxPreviewBytes) throw new ApiError(413, "files_preview_large", "larger than the preview limit");
  const type = sniffImage(buf);
  if (type === "") throw new ApiError(422, "files_not_image", "not an image");
  return { url: URL.createObjectURL(new Blob([buf], { type })), type, size: buf.length };
}

export default function PreviewDialog({ site, path, entry, onClose, onEdit }: Props) {
  const { t } = useTranslation();
  const dialog = useRef<HTMLDialogElement>(null);
  const [loaded, setLoaded] = useState<Loaded | null>(null);
  const [loadError, setLoadError] = useState("");
  const [broken, setBroken] = useState(false);
  const [dims, setDims] = useState<{ w: number; h: number } | null>(null);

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
    let url = "";
    loadImage(site, path).then(
      (l) => {
        url = l.url;
        if (!live) {
          URL.revokeObjectURL(url);
          return;
        }
        setLoaded(l);
      },
      (err: unknown) => {
        if (!live) return;
        const code = err instanceof ApiError ? err.code : "";
        setLoadError(
          code === "files_not_image"
            ? t("files.preview.notImage")
            : code === "files_preview_large"
              ? t("files.preview.tooLarge", { max: formatSize(maxPreviewBytes) })
              : filesMessage(err),
        );
      },
    );
    return () => {
      live = false;
      if (url) URL.revokeObjectURL(url);
    };
  }, [site, path]);

  const folder = parentPath(path);
  const svg = loaded?.type === "image/svg+xml";

  return (
    <dialog
      ref={dialog}
      className="ui-editor ui-preview"
      aria-labelledby="preview-title"
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onClick={(e) => {
        if (e.target === dialog.current) onClose();
      }}
    >
      <div className="ui-editor-head">
        <div className="ui-editor-title">
          <h2 id="preview-title" className="ui-flush">
            {entry.name}
          </h2>
          {folder !== "" && (
            <span className="ui-hint">
              <Trans i18nKey="files.editor.in" values={{ folder }} components={{ code: <span className="ui-mono" /> }} />
            </span>
          )}
        </div>
        <IconButton label={t("files.editor.close")} tipBelow icon={<X size={18} aria-hidden="true" />} onClick={onClose} />
      </div>
      <div className="ui-editor-body ui-preview-body">
        {loadError || broken ? (
          <div className="ui-card-body">
            <Notice tone="err" title={loadError || t("files.preview.broken")} />
          </div>
        ) : loaded === null ? (
          <p className="ui-card-body" aria-busy="true">
            {t("files.loading")}
          </p>
        ) : (
          <div className="ui-preview-stage">
            <img
              src={loaded.url}
              alt={t("files.preview.alt", { name: entry.name })}
              onLoad={(e) => setDims({ w: e.currentTarget.naturalWidth, h: e.currentTarget.naturalHeight })}
              onError={() => setBroken(true)}
            />
          </div>
        )}
      </div>
      <div className="ui-editor-foot">
        <div className="ui-editor-status" aria-live="polite">
          {loaded && !broken && (
            <>
              <span>{typeLabel[loaded.type] ?? loaded.type}</span>
              {dims && dims.w > 0 && <span>{t("files.preview.dims", { w: dims.w, h: dims.h })}</span>}
              <span>{formatSize(loaded.size)}</span>
            </>
          )}
        </div>
        <div className="ui-row">
          {svg && onEdit && (
            <Button icon={<NotePencil size={16} aria-hidden="true" />} onClick={onEdit}>
              {t("files.actions.edit")}
            </Button>
          )}
          <a className="ui-btn" href={downloadUrl(site, path)} download>
            <DownloadSimple size={16} aria-hidden="true" />
            {t("files.actions.download")}
          </a>
          <Button variant="primary" icon={<X size={16} aria-hidden="true" />} onClick={onClose}>
            {t("files.editor.close")}
          </Button>
        </div>
      </div>
    </dialog>
  );
}
