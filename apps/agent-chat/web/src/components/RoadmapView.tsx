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
import { currentTasks, itemProgress } from "../roadmapChecks";
import { ProgressIcon, RoadmapDetails, RoadmapStats } from "./RoadmapDetails";
import { RoadmapMove } from "./RoadmapMove";
import { phaseLabel, type Slot } from "../roadmapMove";
import { RoadmapLinks, RouteForm } from "./RoadmapLinks";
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

function StatusIcon({ item }: { item: RoadmapItem }) {
  const { status } = item;
  const { partial, done, total } = itemProgress(item);
  if (partial) return <ProgressIcon value={done / total} />;
  if (status === "done") return <CircleCheck size={17} />;
  if (status === "in_progress") return <CircleDotDashed size={17} />;
  return <Circle size={17} />;
}

// A live update takes precedence over an earlier HTTP response.
export function RoadmapView({
  room,
  targets,
  channels,
  sourceChange,
  focus,
  visit,
  openMessage,
  editable,
  convert,
  openWork,
  update,
  reconnect,
  notify,
}: {
  room: Room;
  targets: Room[];
  channels: Room[];
  sourceChange?: { room: string; id: number };
  focus?: string;
  visit: (slug: string, id: string) => void;
  openMessage: (room: string, seq: number) => void;
  editable: boolean;
  convert: (item: RoadmapItem) => void;
  openWork: (slug: string, id?: string) => void;
  update?: { slug: string; items: RoadmapItem[] };
  reconnect: number;
  notify: (msg: string) => void;
}) {
  const [items, setItems] = useState<RoadmapItem[] | null>(null);
  const version = useRef(0);
  const [open, setOpen] = useState<Set<string>>(new Set());
  const [editing, setEditing] = useState<RoadmapItem | null>(null);
  const moveFocus = useRef("");
  const [routing, setRouting] = useState<RoadmapItem>();
  const [refresh, reload] = useState(0);
  const choices = (item: RoadmapItem) => targets.filter(
    target => !item.routes?.some(route => route.room === target.slug && route.round === (item.rework_count ?? 0)),
  );
  const [changed, setChanged] = useState<Set<string>>(new Set());
  const previous = useRef<Map<string, string> | null>(null);
  useEffect(() => {
    if (!items) return;
    const before = previous.current;
    const stamps = new Map(items.map((item) => [item.id, JSON.stringify([item.updated_at, item.tasks, item.source, item.routes, item.message_source, item.message_changed])]));
    previous.current = stamps;
    if (!before) return;
    const ids = [...stamps.keys()].filter((id) => before.get(id) !== stamps.get(id));
    if (!ids.length) return;
    setChanged((active) => new Set([...active, ...ids]));
  }, [items]);
  useEffect(() => {
    if (!changed.size) return;
    const timer = window.setTimeout(() => setChanged(new Set()), 6000);
    return () => window.clearTimeout(timer);
  }, [changed]);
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
  }, [room.slug, notify, reconnect, refresh]);
  const latestItems = useRef(items);
  latestItems.current = items;
  useEffect(() => {
    if (sourceChange && latestItems.current?.some(it => it.message_source?.room === sourceChange.room &&
      it.message_source.id === sourceChange.id)) reload(value => value + 1);
  }, [sourceChange]);
  const channelState = JSON.stringify(channels.filter(r => r.server_id === room.server_id)
    .map(r => [r.slug, r.archived, r.channel_type, r.history_revision ?? 0]).sort(([a], [b]) => String(a).localeCompare(String(b))));
  const previousChannels = useRef(channelState);
  useEffect(() => {
    if (previousChannels.current !== channelState) reload(value => value + 1);
    previousChannels.current = channelState;
  }, [channelState]);
  const linkedRooms = useRef(new Set<string>());
  linkedRooms.current = new Set(items?.flatMap(it =>
    [...(it.source ? [it.source.room] : []), ...(it.routes?.map(route => route.room) ?? [])],
  ));
  useEffect(() => {
    if (!update) return;
    if (update.slug !== room.slug) {
      if (linkedRooms.current.has(update.slug)) reload(value => value + 1);
      return;
    }
    version.current++;
    setItems(update.items);
  }, [update, room.slug]);
  const focused = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (!focus || !items || focused.current !== undefined) return;
    focused.current = focus;
    const target = items.find(it => it.id === focus);
    if (!target) return;
    if (target.archived_at || target.status === "done") revealArchive(true);
    setOpen(current => new Set([...current, focus]));
  }, [focus, items]);
  useEffect(() => {
    if (focus && open.has(focus) && focused.current === focus) {
      focused.current = "";
      document.querySelector<HTMLElement>(".roadmap-item[data-item-id='" + CSS.escape(focus) + "']")
        ?.scrollIntoView({ block: "nearest" });
    }
  }, [focus, open]);

  const phases = useMemo(() => {
    const groups = new Map<string, RoadmapItem[]>();
    for (const it of items ?? []) {
      if (it.status !== "done" && !it.archived_at)
        groups.set(it.phase, [...(groups.get(it.phase) ?? []), it]);
    }
    return [...groups.entries()];
  }, [items]);
  const done = items?.filter((it) => it.status === "done").length ?? 0;

  const apply = async (changes: RoadmapChange[], onError = notify) => {
    if (busy || !editable) return false;
    setBusy(true);
    try {
      const request = version.current;
      const saved = await api.updateRoadmap(room.slug, changes);
      const first = changes[0];
      if (first?.op === "move") {
        const moved = saved.find(it => it.id === first.id);
        if (moved) {
          moveFocus.current = moved.id;
          setChanged(active => new Set([...active, moved.id]));
          const old = items?.find(i => i.id === moved.id);
          setEditing(draft => draft?.id === moved.id && draft.updated_at === first.expected_updated_at ? {
            ...draft,
            phase: old?.phase === moved.phase ? draft.phase : moved.phase,
            updated_at: moved.updated_at,
            position: moved.position,
          } : draft);
        }
      }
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
      onError(e instanceof Error ? e.message : "Unable to save the roadmap.");
      reload(value => value + 1);
      return false;
    } finally {
      setBusy(false);
    }
  };
  useEffect(() => {
    if (!moveFocus.current || busy) return;
    const row = document.querySelector<HTMLElement>(".roadmap-phase [data-item-id='" + CSS.escape(moveFocus.current) + "']");
    row?.scrollIntoView({ block: "nearest" });
    row?.querySelector<HTMLButtonElement>(".roadmap-move")?.focus({ preventScroll: true });
    moveFocus.current = "";
  }, [items, busy]);

  const handle = (it: RoadmapItem) => {
    const move = (slot: Slot) => {
      if (!items || busy) return;
      const active = items.filter(i => i.status !== "done" && !i.archived_at);
      void apply([{
        op: "move", id: it.id, expected_updated_at: it.updated_at, phase: slot.phase,
        before_id: slot.before, expected_order: active.map(i => i.id),
      }]);
    };
    return <RoadmapMove item={it} groups={phases} move={move} disabled={busy} />;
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
        value={it?.title}
        onChange={it ? e => setEditing({ ...it, title: e.currentTarget.value }) : undefined}
        placeholder="Item"
        autoFocus={!moveFocus.current}
      />
      <input
        aria-label="Phase"
        name="phase"
        maxLength={80}
        value={it?.phase}
        defaultValue={it ? undefined : phase}
        readOnly={!!it && busy}
        onChange={it ? e => setEditing({ ...it, phase: e.currentTarget.value }) : undefined}
        placeholder="Phase"
      />
      <textarea
        aria-label="Item details"
        name="details"
        maxLength={4000}
        rows={3}
        value={it ? it.details ?? "" : undefined}
        onChange={it ? e => setEditing({ ...it, details: e.currentTarget.value }) : undefined}
        placeholder="Details and checks, one per line. Use [ ] for open and [x] for complete."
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
        {it && handle(it)}
      </div>
    </form>
  );

  return (
    <section className="roadmap" aria-label={room.title}>
      {routing && editable && (
        <RouteForm
          item={routing}
          stale={!items?.some(i => i.id === routing.id && i.updated_at === routing.updated_at &&
            i.status === routing.status && JSON.stringify(i.routes) === JSON.stringify(routing.routes) &&
            JSON.stringify(i.tasks) === JSON.stringify(routing.tasks))}
          choices={choices(routing)}
          busy={busy}
          apply={apply}
          close={() => setRouting(undefined)}
        />
      )}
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
          <p className="roadmap-empty">{editable ? "No items yet. Add the first goal." : "No items yet."}</p>
        )}
        {addingNew &&
          editor(async (e) => {
            const f = fields(e);
            if (await apply([{ op: "add", ...f }])) setAddingNew(false);
          })}
        {phases.map(([phase, list]) => (
          <section key={phase} className="roadmap-phase" data-phase={phase}>
            <h3>
              {phaseLabel(phase, phases)}
              <small>{list.length} active</small>
            </h3>
            <ul>
              {list.map((it) =>
                editable && editing?.id === it.id ? (
                  <li key={it.id} data-item-id={it.id}>
                    {editor(async (e) => {
                      const f = fields(e);
                      if (
                        await apply([
                          { op: "update", id: it.id, expected_updated_at: editing.updated_at, ...f },
                        ])
                      )
                        setEditing(null);
                    }, editing)}
                  </li>
                ) : (
                  <li
                    key={it.id}
                    data-item-id={it.id}
                    className={"roadmap-item " + it.status}
                    data-expanded={open.has(it.id)}
                    data-changed={changed.has(it.id) || undefined}
                  >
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
                        onClick={() =>
                          void apply([
                            {
                              op: "update",
                              id: it.id,
                              expected_updated_at: it.updated_at,
                              status: next[it.status],
                            },
                          ])
                        }
                      >
                        <StatusIcon item={it} />
                      </button>
                      <button
                        type="button"
                        className="roadmap-title"
                        aria-expanded={open.has(it.id)}
                        onClick={() => toggle(it.id)}
                      >
                        {open.has(it.id) ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
                        <span>{it.title}</span>
                        {!!it.rework_count && <b className="rework-badge">Rework ×{it.rework_count}</b>}
                      </button>
                      <RoadmapStats item={it} />
                      {editable && (
                        <span className="roadmap-actions">
                          <button
                            type="button"
                            className="plain"
                            disabled={busy}
                            aria-label={`Edit ${it.title}`}
                            onClick={() => setEditing(it)}
                          >
                            <Pencil size={14} />
                          </button>
                          <button
                            type="button"
                            className="plain"
                            disabled={busy || !!it.tasks?.length || !!it.routes?.length || !!it.delivery_check}
                            aria-label={`Remove ${it.title}`}
                            onClick={() =>
                              window.confirm(`Remove "${it.title}"?`) &&
                              void apply([{ op: "remove", id: it.id }])
                            }
                          >
                            <Trash2 size={14} />
                          </button>
                          {handle(it)}
                        </span>
                      )}
                    </div>
                    {open.has(it.id) && (
                      <RoadmapDetails
                        item={it}
                        busy={busy}
                        openWork={openWork}
                        convert={editable ? () => convert(it) : undefined}
                        route={editable && choices(it).length ? () => setRouting(it) : undefined}
                        save={
                          editable
                            ? (details) =>
                                void apply([
                                  { op: "update", id: it.id, expected_updated_at: it.updated_at, details },
                                ])
                            : undefined
                        }
                      >
                        <RoadmapLinks item={it} visit={visit} openMessage={openMessage} />
                        <CompletionHistory item={it} />
                      </RoadmapDetails>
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
                  <Plus size={14} /> Add to {phaseLabel(phase, phases)}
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
                      <RoadmapDetails busy={busy} item={it} openWork={openWork}>
                        <RoadmapLinks item={it} visit={visit} openMessage={openMessage} />
                        <small>
                          {phaseLabel(it.phase, phases)} · {it.id}
                        </small>
                        <CompletionHistory item={it} />
                      </RoadmapDetails>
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
