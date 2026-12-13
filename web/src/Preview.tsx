// SPDX-License-Identifier: AGPL-3.0-or-later

// The image preview of the file manager (ADR-0040). It loads the file
// through the same download address as the editor, checks the first bytes
// (image.ts) and shows the picture from a blob: address in an <img>
// element only, which keeps scripts in an SVG from running.

import { DownloadSimple, NotePencil, X } from "@phosphor-icons/react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";

import { ApiError } from "./api";
import { InFileDialog, useFileDialog, type FileBytes } from "./FileDialog";
import { downloadUrl, fetchFile, filesMessage, formatSize, parentPath, type FileEntry } from "./files";
import { maxPreviewBytes, sniffImage } from "./image";
import { Button, IconButton, Notice } from "./ui";

type Props = {
  site: string;
  /** The file's path in the home. */
  path: string;
  entry: FileEntry;
  onClose: () => void;
  /** The file's bytes when they are loaded already (from the editor). */
  initial?: FileBytes | undefined;
  /** Opens the file in the editor with its bytes; offered for SVG, which
   *  is text. */
  onEdit?: ((b: FileBytes) => void) | undefined;
};

type Loaded = { url: string; type: string; size: number; bytes: FileBytes };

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

/** toImage returns a blob: address of a file's bytes with the type found
 *  in them, or explains why they cannot be shown. */
export function toImage(bytes: FileBytes): Loaded {
  const { buf } = bytes;
  if (buf.length > maxPreviewBytes) throw new ApiError(413, "files_preview_large", "larger than the preview limit");
  const type = sniffImage(buf);
  if (type === "") throw new ApiError(422, "files_not_image", "not an image");
  return { url: URL.createObjectURL(new Blob([buf as BlobPart], { type })), type, size: buf.length, bytes };
}

export default function PreviewDialog(props: Props) {
  return (
    <InFileDialog>
      <Preview {...props} />
    </InFileDialog>
  );
}

function Preview({ site, path, entry, onClose, initial, onEdit }: Props) {
  const { t } = useTranslation();
  const shell = useFileDialog();
  const [loaded, setLoaded] = useState<Loaded | null>(null);
  const [loadError, setLoadError] = useState("");
  const [broken, setBroken] = useState(false);
  const [dims, setDims] = useState<{ w: number; h: number } | null>(null);

  const fail = (err: unknown) => {
    const code = err instanceof ApiError ? err.code : "";
    setLoadError(
      code === "files_not_image"
        ? t("files.preview.notImage")
        : code === "files_preview_large"
          ? t("files.preview.tooLarge", { max: formatSize(maxPreviewBytes) })
          : filesMessage(err),
    );
  };

  // Bytes handed over by the editor are shown before the first paint, so
  // switching shows no "Loading" in between.
  const url = useRef("");
  useLayoutEffect(() => {
    if (!initial) return;
    try {
      const l = toImage(initial);
      url.current = l.url;
      setLoaded(l);
    } catch (err) {
      fail(err);
    }
  }, []);

  useEffect(() => {
    let live = true;
    if (!initial)
      fetchFile(site, path).then((b) => {
        if (!live) return;
        try {
          const l = toImage(b);
          url.current = l.url;
          setLoaded(l);
        } catch (err) {
          fail(err);
        }
      }, (err: unknown) => live && fail(err));
    return () => {
      live = false;
      if (url.current) URL.revokeObjectURL(url.current);
    };
  }, [site, path]);

  shell.onDismiss.current = onClose;

  const folder = parentPath(path);
  const svg = loaded?.type === "image/svg+xml";

  return (
    <>
      <div className="ui-editor-head">
        <div className="ui-editor-title">
          <h2 id={shell.labelId} className="ui-flush">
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
            <Button icon={<NotePencil size={16} aria-hidden="true" />} onClick={() => onEdit(loaded.bytes)}>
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
    </>
  );
}
