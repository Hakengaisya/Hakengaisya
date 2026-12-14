import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import {
  Archive,
  RotateCcw,
  ChevronDown,
  ChevronRight,
  Circle,
  CircleCheck,
  CircleDotDashed,
  Pencil,
  Plus,
  Trash2,
} from "lucide-react";
import { api } from "../api/client";
import type { RoadmapChange, RoadmapItem, RoadmapStatus, Room } from "../types/domain";
import "../styles/roadmap.css";

function completedDate(at?: string) {
  if (!at) return "Date unknown";
  const d = new Date(at);
  if (!Number.isFinite(d.getTime())) return "Date unknown";
  return [
    d.getFullYear(),
    String(d.getMonth() + 1).padStart(2, "0"),
    String(d.getDate()).padStart(2, "0"),
  ].join("-");
}
const currentTasks = (item: RoadmapItem) =>
  (item.tasks ?? []).filter((t) => (t.round ?? 0) === (item.rework_count ?? 0) && t.state !== "cancelled");
function CompletionHistory({ item }: { item: RoadmapItem }) {
  if (!item.completions?.length) return null;
  return (
    <ol className="completion-history">
      {item.completions.map((entry, index) => (
        <li key={index}>
          <CircleCheck size={13} /> Completed {completedDate(entry.completed_at)}
          {entry.completed_by && <span> · {entry.completed_by}</span>}
        </li>
      ))}
    </ol>
  );
}

const next: Record<RoadmapStatus, RoadmapStatus> = {
  pending: "in_progress",
  in_progress: "done",
  done: "pending",
};
const label: Record<RoadmapStatus, string> = {
  pending: "Pending",
  in_progress: "In progress",
  done: "Done",
};

function StatusIcon({ status }: { status: RoadmapStatus }) {
  if (status === "done") return <CircleCheck size={17} />;
  if (status === "in_progress") return <CircleDotDashed size={17} />;
  return <Circle size={17} />;
}

// A live update takes precedence over an earlier HTTP response.
export function RoadmapView({
  room,
  editable,
  convert,
  openWork,
  update,
  reconnect,
  notify,
}: {
  room: Room;
  editable: boolean;
  convert: (item: RoadmapItem) => void;
  openWork: (slug: string, id?: string) => void;
  update?: RoadmapItem[];
  reconnect: number;
  notify: (msg: string) => void;
}) {
  const [items, setItems] = useState<RoadmapItem[] | null>(null);
  const version = useRef(0);
  const [open, setOpen] = useState<Set<string>>(new Set());
  const [editing, setEditing] = useState<string | null>(null);
  // The phase whose add form is open, and whether the top add form is open.
  const [adding, setAdding] = useState<string | null>(null);
  const [addingNew, setAddingNew] = useState(false);
  const [busy, setBusy] = useState(false);
  const [archiveVisible, revealArchive] = useState(false);
  const [undo, setUndo] = useState<{ id: string; at: string; title: string }>();
  const archived = useMemo(
    () =>
      (items ?? [])
        .filter((it) => it.status === "done" || it.archived_at)
        .sort(
          (a, b) =>
            (b.completed_at ? Date.parse(b.completed_at) : 0) -
              (a.completed_at ? Date.parse(a.completed_at) : 0) || a.position - b.position,
        ),
    [items],
  );
  useEffect(() => {
    if (!undo) return;
    const timer = window.setTimeout(
      () => setUndo(undefined),
      Math.min(5000, Math.max(0, 5000 + Date.parse(undo.at) - Date.now())),
    );
    return () => window.clearTimeout(timer);
  }, [undo]);

  useEffect(() => {
    const snapshot = ++version.current;
    void api
      .roadmap(room.slug)
      .then((list) => {
        if (snapshot === version.current) setItems(list);
      })
      .catch((e) => {
        if (snapshot === version.current)
          notify(e instanceof Error ? e.message : "Unable to load the roadmap.");
      });
    return () => {
      version.current++;
    };
  }, [room.slug, notify, reconnect]);
  useEffect(() => {
    if (!update) return;
    version.current++;
    setItems(update);
  }, [update]);

  const phases = useMemo(() => {
    const groups = new Map<string, RoadmapItem[]>();
    for (const it of items ?? []) {
      if (it.status !== "done" && !it.archived_at)
        groups.set(it.phase, [...(groups.get(it.phase) ?? []), it]);
    }
    return [...groups.entries()];
  }, [items]);
  const done = items?.filter((it) => it.status === "done").length ?? 0;

  const apply = async (changes: RoadmapChange[]) => {
    if (busy || !editable) return false;
    setBusy(true);
    try {
      const request = version.current;
      const saved = await api.updateRoadmap(room.slug, changes);
      const first = changes[0];
      if (first?.op === "update" && first.status === "done") {
        const completed = saved.find((it) => it.id === first.id);
        if (completed?.completed_at)
          setUndo({ id: completed.id, at: completed.completed_at, title: completed.title });
      } else if (first?.op === "undo" || first?.op === "reopen") {
        setUndo(undefined);
        setOpen((prev) => new Set([...prev, first.id]));
      }
      if (version.current === request) {
        version.current++;
        setItems(saved);
      }
      return true;
    } catch (e) {
      notify(e instanceof Error ? e.message : "Unable to save the roadmap.");
      return false;
    } finally {
      setBusy(false);
    }
  };
  const toggle = (id: string) =>
    setOpen((prev) => {
      const s = new Set(prev);
      if (!s.delete(id)) s.add(id);
      return s;
    });
  const fields = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    return {
      title: String(data.get("title") ?? "").trim(),
      phase: String(data.get("phase") ?? "").trim(),
      details: String(data.get("details") ?? "").trim(),
    };
  };

  const editor = (submit: (e: FormEvent<HTMLFormElement>) => void, it?: RoadmapItem, phase = "") => (
    <form className="roadmap-form" onSubmit={submit}>
      <input
        aria-label="Item title"
        name="title"
        required
        maxLength={200}
        defaultValue={it?.title}
        placeholder="Item"
        autoFocus
      />
      <input
        aria-label="Phase"
        name="phase"
        maxLength={80}
        defaultValue={it?.phase ?? phase}
        placeholder="Phase"
      />
      <textarea
        aria-label="Item details"
        name="details"
        maxLength={4000}
        rows={3}
        defaultValue={it?.details}
        placeholder="Details (shown when opened)"
      />
      <div>
        <button type="submit" className="primary" disabled={busy}>
          Save
        </button>
        <button
          type="button"
          className="secondary"
          onClick={() => {
            setEditing(null);
            setAdding(null);
            setAddingNew(false);
          }}
        >
          Cancel
        </button>
      </div>
    </form>
  );

  return (
    <section className="roadmap" aria-label={room.title}>
      <header className="roadmap-bar">
        <strong>
          {done} / {items?.length ?? 0} done
        </strong>
        <div className="roadmap-progress" aria-hidden>
          <span style={{ width: items?.length ? `${(done / items.length) * 100}%` : 0 }} />
        </div>
        {editable && (
          <button type="button" className="secondary" disabled={busy} onClick={() => setAddingNew(true)}>
            <Plus size={15} /> Add item
          </button>
        )}
      </header>
      <div className="roadmap-scroll">
        {!!archived.length && !phases.length && !addingNew && (
          <p className="roadmap-empty">All items complete. Open the archive to review or reopen them.</p>
        )}
        {items?.length === 0 && !addingNew && (
          <p className="roadmap-empty">
            {editable ? "No items yet. Add the first goal." : "No items yet."}
          </p>
        )}
        {addingNew &&
          editor(async (e) => {
            const f = fields(e);
            if (await apply([{ op: "add", ...f }])) setAddingNew(false);
          })}
        {phases.map(([phase, list]) => (
          <section key={phase} className="roadmap-phase">
            <h3>
              {phase || "General"}
              <small>{list.length} active</small>
            </h3>
            <ul>
              {list.map((it) =>
                editable && editing === it.id ? (
                  <li key={it.id}>
                    {editor(async (e) => {
                      const f = fields(e);
                      if (await apply([{ op: "update", id: it.id, ...f }])) setEditing(null);
                    }, it)}
                  </li>
                ) : (
                  <li key={it.id} data-item-id={it.id} className={"roadmap-item " + it.status}>
                    <div className="roadmap-row">
                      <button
                        type="button"
                        className="roadmap-status"
                        disabled={!editable || busy || !!currentTasks(it).length}
                        title={
                          currentTasks(it).length
                            ? "This item follows its tasks"
                            : label[it.status] + (editable ? " · click to change" : "")
                        }
                        aria-label={`${it.title}: ${label[it.status]}`}
                        onClick={() => void apply([{ op: "update", id: it.id, status: next[it.status] }])}
                      >
                        <StatusIcon status={it.status} />
                      </button>
                      <button
                        type="button"
                        className="roadmap-title"
                        aria-expanded={open.has(it.id)}
                        onClick={() => toggle(it.id)}
                      >
                        {it.details || it.completions?.length || editable ? (
                          open.has(it.id) ? (
                            <ChevronDown size={14} />
                          ) : (
                            <ChevronRight size={14} />
                          )
                        ) : (
                          <span className="roadmap-spacer" />
                        )}
                        <span>{it.title}</span>
                        {!!it.rework_count && <b className="rework-badge">Rework ×{it.rework_count}</b>}
                      </button>
                      {editable && (
                        <span className="roadmap-actions">
                          <button
                            type="button"
                            className="plain"
                            disabled={busy}
                            aria-label={`Edit ${it.title}`}
                            onClick={() => setEditing(it.id)}
                          >
                            <Pencil size={14} />
                          </button>
                          <button
                            type="button"
                            className="plain"
                            disabled={busy || !!it.tasks?.length}
                            aria-label={`Remove ${it.title}`}
                            onClick={() =>
                              window.confirm(`Remove "${it.title}"?`) &&
                              void apply([{ op: "remove", id: it.id }])
                            }
                          >
                            <Trash2 size={14} />
                          </button>
                        </span>
                      )}
                    </div>
                    {!!it.tasks?.length && (
                      <div className="linked-tasks">
                        {!!currentTasks(it).length && (
                          <small>
                            {currentTasks(it).filter((t) => t.state === "accepted").length}/
                            {currentTasks(it).length} accepted
                          </small>
                        )}
                        {it.tasks.map((t) => (
                          <button
                            key={t.room + "/" + t.id}
                            type="button"
                            title={t.title + " · " + t.state}
                            onClick={() => openWork(t.room, t.id)}
                          >
                            #{t.room} / {t.id}
                            {(t.round ?? 0) < (it.rework_count ?? 0)
                              ? " · Previous round"
                              : t.state === "cancelled"
                                ? " · Cancelled"
                                : ""}
                          </button>
                        ))}
                      </div>
                    )}
                    {open.has(it.id) && (
                      <div className="roadmap-details">
                        {it.details && <p>{it.details}</p>}
                        <CompletionHistory item={it} />
                        {editable && it.status !== "done" && (
                          <button
                            className="secondary"
                            type="button"
                            disabled={busy}
                            onClick={() => convert(it)}
                          >
                            <Plus size={15} />
                            Create task
                          </button>
                        )}
                        <small>
                          {label[it.status]}
                          {it.updated_by ? " · " + it.updated_by : ""} ·{" "}
                          {new Date(it.updated_at).toLocaleString()}
                        </small>
                      </div>
                    )}
                  </li>
                ),
              )}
            </ul>
            {editable &&
              (adding === phase ? (
                editor(
                  async (e) => {
                    const f = fields(e);
                    if (await apply([{ op: "add", ...f }])) setAdding(null);
                  },
                  undefined,
                  phase,
                )
              ) : (
                <button
                  type="button"
                  className="plain roadmap-add"
                  disabled={busy}
                  onClick={() => setAdding(phase)}
                >
                  <Plus size={14} /> Add to {phase || "General"}
                </button>
              ))}
          </section>
        ))}
        {archived.length > 0 && (
          <section className="roadmap-archive">
            <button
              className="archive-heading"
              type="button"
              aria-expanded={archiveVisible}
              onClick={() => revealArchive(!archiveVisible)}
            >
              {archiveVisible ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
              <Archive size={16} /> Archive <span>{archived.length}</span>
            </button>
            {archiveVisible && (
              <ul>
                {archived.map((it) => (
                  <li key={it.id} className="roadmap-item done" data-item-id={it.id}>
                    <div className="roadmap-row">
                      <CircleCheck size={16} />
                      <button
                        className="roadmap-title"
                        type="button"
                        aria-expanded={open.has(it.id)}
                        onClick={() => toggle(it.id)}
                      >
                        {open.has(it.id) ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
                        <span>{it.title}</span>
                        {!!it.rework_count && <b className="rework-badge">Rework ×{it.rework_count}</b>}
                      </button>
                      <time
                        title={
                          it.completed_at
                            ? new Date(it.completed_at).toLocaleString()
                            : "No completion date was recorded"
                        }
                        dateTime={it.completed_at}
                      >
                        {completedDate(it.completed_at)}
                      </time>
                      {editable && (
                        <button
                          className="secondary archive-reopen"
                          type="button"
                          disabled={busy}
                          aria-label={"Reopen " + it.title}
                          onClick={() => void apply([{ op: "reopen", id: it.id }])}
                        >
                          <RotateCcw size={13} />
                          Reopen
                        </button>
                      )}
                    </div>
                    {open.has(it.id) && (
                      <div className="roadmap-details">
                        <small>
                          {it.phase || "General"} · {it.id}
                        </small>
                        {it.details && <p>{it.details}</p>}
                        <CompletionHistory item={it} />
                        {it.tasks?.map((t) => (
                          <button
                            className="secondary"
                            key={t.room + "/" + t.id}
                            onClick={() => openWork(t.room, t.id)}
                          >
                            {t.id} · {t.title}
                          </button>
                        ))}
                      </div>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </section>
        )}
      </div>
      {editable && undo && archived.some((it) => it.id === undo.id && it.completed_at === undo.at) && (
        <div role="status" className="roadmap-undo">
          <Archive size={15} />
          <span>Archived · {undo.title}</span>
          <button
            type="button"
            className="secondary"
            disabled={busy}
            onClick={() => void apply([{ op: "undo", id: undo.id, expected_completed_at: undo.at }])}
          >
            <RotateCcw size={14} />
            Undo
          </button>
        </div>
      )}
    </section>
  );
}
