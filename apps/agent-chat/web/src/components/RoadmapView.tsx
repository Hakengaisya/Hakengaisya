import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { ChevronDown, ChevronRight, Circle, CircleCheck, CircleDotDashed, Pencil, Plus, Trash2 } from "lucide-react";
import { api } from "../api/client";
import type { RoadmapChange, RoadmapItem, RoadmapStatus, Room } from "../types/domain";
import "../styles/roadmap.css";

const next: Record<RoadmapStatus, RoadmapStatus> = { pending: "in_progress", in_progress: "done", done: "pending" };
const label: Record<RoadmapStatus, string> = { pending: "Pending", in_progress: "In progress", done: "Done" };

function StatusIcon({ status }: { status: RoadmapStatus }) {
  if (status === "done") return <CircleCheck size={17} />;
  if (status === "in_progress") return <CircleDotDashed size={17} />;
  return <Circle size={17} />;
}

// A live update takes precedence over an earlier HTTP response.
export function RoadmapView({
  room,
  editable,
  update,
  reconnect,
  notify,
}: {
  room: Room;
  editable: boolean;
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

  useEffect(() => {
    const snapshot = ++version.current;
    void api.roadmap(room.slug).then((list) => {
      if (snapshot === version.current) setItems(list);
    }).catch((e) => {
      if (snapshot === version.current) notify(e instanceof Error ? e.message : "Unable to load the roadmap.");
    });
    return () => { version.current++; };
  }, [room.slug, notify, reconnect]);
  useEffect(() => {
    if (!update) return;
    version.current++;
    setItems(update);
  }, [update]);

  const phases = useMemo(() => {
    const groups = new Map<string, RoadmapItem[]>();
    for (const it of items ?? []) groups.set(it.phase, [...(groups.get(it.phase) ?? []), it]);
    return [...groups.entries()];
  }, [items]);
  const done = items?.filter((it) => it.status === "done").length ?? 0;

  const apply = async (changes: RoadmapChange[]) => {
    if (busy || !editable) return false;
    setBusy(true);
    try {
      const request = version.current;
      const saved = await api.updateRoadmap(room.slug, changes);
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
      <input aria-label="Item title" name="title" required maxLength={200} defaultValue={it?.title} placeholder="Item" autoFocus />
      <input aria-label="Phase" name="phase" maxLength={80} defaultValue={it?.phase ?? phase} placeholder="Phase" />
      <textarea aria-label="Item details" name="details" maxLength={4000} rows={3} defaultValue={it?.details} placeholder="Details (shown when opened)" />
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
        {items?.length === 0 && !addingNew && (
          <p className="roadmap-empty">{editable ? "No items yet. Add the first goal." : "No items yet."}</p>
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
              <small>
                {list.filter((it) => it.status === "done").length} / {list.length}
              </small>
            </h3>
            <ul>
              {list.map((it) =>
                editing === it.id ? (
                  <li key={it.id}>
                    {editor(async (e) => {
                      const f = fields(e);
                      if (await apply([{ op: "update", id: it.id, ...f }])) setEditing(null);
                    }, it)}
                  </li>
                ) : (
                  <li key={it.id} className={"roadmap-item " + it.status}>
                    <div className="roadmap-row">
                      <button
                        type="button"
                        className="roadmap-status"
                        disabled={!editable || busy}
                        title={label[it.status] + (editable ? " · click to change" : "")}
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
                        {it.details ? (
                          open.has(it.id) ? <ChevronDown size={14} /> : <ChevronRight size={14} />
                        ) : (
                          <span className="roadmap-spacer" />
                        )}
                        <span>{it.title}</span>
                      </button>
                      {editable && (
                        <span className="roadmap-actions">
                          <button type="button" className="plain" disabled={busy} aria-label={`Edit ${it.title}`} onClick={() => setEditing(it.id)}>
                            <Pencil size={14} />
                          </button>
                          <button
                            type="button"
                            className="plain"
                            disabled={busy}
                            aria-label={`Remove ${it.title}`}
                            onClick={() => window.confirm(`Remove "${it.title}"?`) && void apply([{ op: "remove", id: it.id }])}
                          >
                            <Trash2 size={14} />
                          </button>
                        </span>
                      )}
                    </div>
                    {open.has(it.id) && (
                      <div className="roadmap-details">
                        {it.details && <p>{it.details}</p>}
                        <small>
                          {label[it.status]}
                          {it.updated_by ? " · " + it.updated_by : ""} · {new Date(it.updated_at).toLocaleString()}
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
                <button type="button" className="plain roadmap-add" disabled={busy} onClick={() => setAdding(phase)}>
                  <Plus size={14} /> Add to {phase || "General"}
                </button>
              ))}
          </section>
        ))}
      </div>
    </section>
  );
}
