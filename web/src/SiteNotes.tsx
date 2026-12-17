// SPDX-License-Identifier: AGPL-3.0-or-later

import { useEffect, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { getNote, noteParts, setNote, type NoteKind, type SiteNote } from "./notes";
import { siteMessage, type Site } from "./sites";
import { Badge, Button, Card, Field, Notice, RelTime } from "./ui";

/**
 * SiteNotes shows the notes of a site that the role may read (ADR-0099):
 * the internal note for admins and managers and the agency note, which the
 * agency of the site reads too. Users get nothing.
 */
export function SiteNotes({ site, kinds }: { site: Site; kinds: NoteKind[] }) {
  if (kinds.length === 0) return null;
  return (
    <div className={kinds.length > 1 ? "ui-two" : undefined}>
      {kinds.map((k) => (
        <NoteCard key={k} site={site} kind={k} />
      ))}
    </div>
  );
}

/** NoteText shows a note as plain text with its line breaks; web and email addresses are links. */
export function NoteText({ body }: { body: string }) {
  return (
    <p className="ui-note-text">
      {noteParts(body).map((p, i) =>
        p.href ? (
          <a key={i} href={p.href} target="_blank" rel="noopener noreferrer">
            {p.text}
          </a>
        ) : (
          <span key={i}>{p.text}</span>
        ),
      )}
    </p>
  );
}

function NoteCard({ site, kind }: { site: Site; kind: NoteKind }) {
  const { t } = useTranslation();
  const [note, setLoaded] = useState<SiteNote | null>(null);
  const [text, setText] = useState("");
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");

  useEffect(() => {
    let live = true;
    setLoaded(null);
    setEditing(false);
    getNote(site.name, kind)
      .then((n) => live && setLoaded(n))
      .catch((err) => live && setError(siteMessage(err)));
    return () => {
      live = false;
    };
  }, [site.name, kind]);

  const max = note?.maxLength ?? 10000;
  const length = [...text.trim()].length;

  function edit() {
    setText(note?.body ?? "");
    setDone("");
    setError("");
    setEditing(true);
  }

  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    setDone("");
    try {
      const n = await setNote(site.name, kind, text);
      setLoaded(n);
      setEditing(false);
      setDone(n.body ? t("sites.notes.saved") : t("sites.notes.removed"));
    } catch (err) {
      setError(siteMessage(err));
    } finally {
      setBusy(false);
    }
  }

  const title = t(kind === "internal" ? "sites.notes.internal" : "sites.notes.agency");
  const who = <Badge tone="off">{t(kind === "internal" ? "sites.notes.internalWho" : "sites.notes.agencyWho")}</Badge>;
  return (
    <Card title={title} actions={who}>
      <div className="ui-stack">
        {note === null && !error && <p aria-busy="true">{t("common.status.loading")}</p>}
        {note !== null && !editing && (
          <>
            {note.body ? <NoteText body={note.body} /> : <p className="ui-hint ui-flush">{t("sites.notes.empty")}</p>}
            {note.updatedAt && (
              <p className="ui-hint ui-flush">
                {note.updatedBy ? t("sites.notes.changedBy", { user: note.updatedBy }) : t("sites.notes.changed")} <RelTime iso={note.updatedAt} />
              </p>
            )}
          </>
        )}
        {editing && (
          <form className="ui-stack" onSubmit={(e) => void save(e)} noValidate>
            <Field label={t("sites.notes.label")} hint={t("sites.notes.hint", { length, max })} {...(length > max && { error: t("sites.notes.tooLong", { max }) })}>
              <textarea className="ui-input ui-textarea" rows={8} value={text} onChange={(e) => setText(e.target.value)} autoFocus />
            </Field>
            <div className="ui-row">
              <Button type="submit" variant="primary" disabled={busy || length > max || text.trim() === (note?.body ?? "")}>
                {t("sites.notes.save")}
              </Button>
              <Button type="button" variant="secondary" disabled={busy} onClick={() => setEditing(false)}>
                {t("common.actions.cancel")}
              </Button>
            </div>
          </form>
        )}
        {error && <Notice tone="err" title={error} />}
        {done && <Notice tone="ok" title={done} />}
        {note !== null && !editing && (
          <div className="ui-row">
            <Button type="button" variant="secondary" onClick={edit}>
              {note.body ? t("sites.notes.edit") : t("sites.notes.add")}
            </Button>
          </div>
        )}
      </div>
    </Card>
  );
}
