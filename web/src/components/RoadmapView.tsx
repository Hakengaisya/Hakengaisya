import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Check,
  CheckCircle2,
  Circle,
  Clock,
  ListChecks,
  Pencil,
  Plus,
  Trash2,
  X,
} from "lucide-react";
import {
  type RoadmapChange,
  type RoadmapItem,
  type RoadmapStatus,
  type Room,
} from "../types/domain";
import { api } from "../api/client";

interface RoadmapViewProps {
  room: Room;
  authorName?: string;
  update?: RoadmapItem[];
  reloadNonce?: number;
  onNotify: (msg: string) => void;
}

const NEXT_STATUS: Record<RoadmapStatus, RoadmapStatus> = {
  pending: "in_progress",
  in_progress: "done",
  done: "pending",
};

const STATUS_LABEL: Record<RoadmapStatus, string> = {
  pending: "Pending",
  in_progress: "In progress",
  done: "Done",
};

function formatRoadmapTimestamp(iso: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString([], {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

export const RoadmapView: React.FC<RoadmapViewProps> = ({
  room,
  authorName,
  update,
  reloadNonce = 0,
  onNotify,
}) => {
  const [items, setItems] = useState<RoadmapItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const versionRef = useRef(0);
  const initialLoadedRef = useRef(false);

  const [showAdd, setShowAdd] = useState(false);
  const [addPhase, setAddPhase] = useState("");
  const [addTitle, setAddTitle] = useState("");
  const [addDetails, setAddDetails] = useState("");
  const [addStatus, setAddStatus] = useState<RoadmapStatus>("pending");

  const [editingId, setEditingId] = useState<string | null>(null);
  const [editPhase, setEditPhase] = useState("");
  const [editTitle, setEditTitle] = useState("");
  const [editDetails, setEditDetails] = useState("");
  const [editStatus, setEditStatus] = useState<RoadmapStatus>("pending");

  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    const loadVersion = ++versionRef.current;
    if (!initialLoadedRef.current) {
      setLoading(true);
    }
    setError("");
    void api
      .roadmap(room.slug)
      .then((list) => {
        if (!cancelled && versionRef.current === loadVersion) {
          initialLoadedRef.current = true;
          setItems(list);
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled && versionRef.current === loadVersion) {
          setError(err instanceof Error ? err.message : "Failed to load roadmap");
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [room.slug, reloadNonce]);

  useEffect(() => {
    if (update) {
      versionRef.current += 1;
      initialLoadedRef.current = true;
      setItems(update);
      setLoading(false);
    }
  }, [update]);

  const applyChanges = useCallback(
    async (changes: RoadmapChange[]) => {
      if (busy || room.archived) return;
      const reqVersion = versionRef.current;
      setBusy(true);
      setError("");
      try {
        const next = await api.updateRoadmap(room.slug, changes, {
          author_name: authorName,
        });
        if (versionRef.current === reqVersion) {
          versionRef.current += 1;
          initialLoadedRef.current = true;
          setItems(next);
        }
        return true;
      } catch (err: unknown) {
        const msg = err instanceof Error ? err.message : "Failed to update roadmap";
        setError(msg);
        onNotify(msg);
        return false;
      } finally {
        setBusy(false);
      }
    },
    [authorName, busy, onNotify, room.archived, room.slug],
  );

  const phases = useMemo(() => {
    const order: string[] = [];
    const groups = new Map<string, { rawPhase: string; items: RoadmapItem[] }>();
    for (const item of items) {
      const label = item.phase || "General";
      let entry = groups.get(label);
      if (!entry) {
        entry = { rawPhase: item.phase, items: [] };
        groups.set(label, entry);
        order.push(label);
      }
      entry.items.push(item);
    }
    return order.map((name) => {
      const group = groups.get(name)!;
      const done = group.items.filter((it) => it.status === "done").length;
      return {
        name,
        rawPhase: group.rawPhase,
        items: group.items,
        done,
      };
    });
  }, [items]);

  const doneCount = useMemo(
    () => items.filter((it) => it.status === "done").length,
    [items],
  );
  const progressPct = items.length > 0 ? Math.round((doneCount / items.length) * 100) : 0;

  const openAddForm = (initialPhase = "") => {
    setEditingId(null);
    setConfirmDeleteId(null);
    setAddPhase(initialPhase);
    setAddTitle("");
    setAddDetails("");
    setAddStatus("pending");
    setShowAdd(true);
  };

  const handleAddSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const title = addTitle.trim();
    if (!title) return;
    const ok = await applyChanges([
      {
        op: "add",
        phase: addPhase.trim(),
        title,
        details: addDetails.trim(),
        status: addStatus,
      },
    ]);
    if (ok) {
      setShowAdd(false);
      setAddTitle("");
      setAddDetails("");
    }
  };

  const handleCycleStatus = async (item: RoadmapItem) => {
    const next = NEXT_STATUS[item.status] ?? "pending";
    await applyChanges([{ op: "update", id: item.id, status: next }]);
  };

  const startEdit = (item: RoadmapItem) => {
    setShowAdd(false);
    setConfirmDeleteId(null);
    setEditingId(item.id);
    setEditPhase(item.phase);
    setEditTitle(item.title);
    setEditDetails(item.details ?? "");
    setEditStatus(item.status);
  };

  const handleEditSubmit = async (e: React.FormEvent, id: string) => {
    e.preventDefault();
    const title = editTitle.trim();
    if (!title) return;
    const ok = await applyChanges([
      {
        op: "update",
        id,
        phase: editPhase.trim(),
        title,
        details: editDetails.trim(),
        status: editStatus,
      },
    ]);
    if (ok) {
      setEditingId(null);
    }
  };

  const handleRemove = async (id: string) => {
    const ok = await applyChanges([{ op: "remove", id }]);
    if (ok) {
      if (confirmDeleteId === id) setConfirmDeleteId(null);
      if (expandedId === id) setExpandedId(null);
    }
  };

  const renderStatusIcon = (status: RoadmapStatus) => {
    if (status === "done") return <CheckCircle2 size={16} />;
    if (status === "in_progress") return <Clock size={16} />;
    return <Circle size={16} />;
  };

  return (
    <section className="roadmap-view" aria-label={`Roadmap for #${room.slug}`}>
      <div className="roadmap-bar">
        <div className="roadmap-bar-summary">
          <ListChecks size={15} className="roadmap-bar-icon" />
          <span className="roadmap-bar-count tabular">
            {doneCount} / {items.length} done
          </span>
          <div className="roadmap-progress" aria-label={`${progressPct}% complete`}>
            <div
              className="roadmap-progress-fill"
              style={{ width: `${progressPct}%` }}
            />
          </div>
        </div>
        {!room.archived && (
          <button
            type="button"
            className="btn btn-primary"
            disabled={busy}
            onClick={() => openAddForm("")}
          >
            <Plus size={13} />
            <span>Add item</span>
          </button>
        )}
      </div>

      {error && (
        <div className="roadmap-error" role="alert">
          {error}
        </div>
      )}

      {showAdd && !room.archived && (
        <form className="roadmap-form" onSubmit={(e) => void handleAddSubmit(e)}>
          <div className="roadmap-form-grid">
            <input
              type="text"
              className="input"
              value={addPhase}
              disabled={busy}
              onChange={(e) => setAddPhase(e.target.value)}
              placeholder="Phase (e.g. Phase 1: Foundation)"
              maxLength={80}
              aria-label="Roadmap item phase"
            />
            <select
              className="input"
              value={addStatus}
              disabled={busy}
              onChange={(e) => setAddStatus(e.target.value as RoadmapStatus)}
              aria-label="Roadmap item initial status"
            >
              <option value="pending">Pending</option>
              <option value="in_progress">In progress</option>
              <option value="done">Done</option>
            </select>
            <input
              type="text"
              className="input roadmap-form-title"
              value={addTitle}
              disabled={busy}
              onChange={(e) => setAddTitle(e.target.value)}
              placeholder="Item title..."
              maxLength={200}
              required
              autoFocus
              aria-label="Roadmap item title"
            />
          </div>
          <textarea
            className="textarea"
            rows={2}
            value={addDetails}
            disabled={busy}
            onChange={(e) => setAddDetails(e.target.value)}
            placeholder="Optional acceptance criteria or context..."
            maxLength={4000}
            aria-label="Roadmap item details"
          />
          <div className="roadmap-form-actions">
            <button type="button" className="btn" disabled={busy} onClick={() => setShowAdd(false)}>
              <X size={13} />
              <span>Cancel</span>
            </button>
            <button type="submit" className="btn btn-primary" disabled={busy || !addTitle.trim()}>
              <Check size={13} />
              <span>{busy ? "Adding..." : "Add item"}</span>
            </button>
          </div>
        </form>
      )}

      {loading ? (
        <div className="roadmap-empty">Loading roadmap...</div>
      ) : items.length === 0 ? (
        <div className="roadmap-empty">
          <div className="roadmap-empty-title">No roadmap items yet</div>
          <div className="roadmap-empty-sub">
            Organize milestones across phases and track progress with your agents in real time.
          </div>
        </div>
      ) : (
        <div className="roadmap-phases">
          {phases.map((group) => (
            <div key={group.name} className="roadmap-phase">
              <div className="roadmap-phase-head">
                <div className="roadmap-phase-title-wrap">
                  <h3 className="roadmap-phase-title">{group.name}</h3>
                  <span className="roadmap-phase-count tabular">
                    {group.done} / {group.items.length}
                  </span>
                </div>
                {!room.archived && (
                  <button
                    type="button"
                    className="btn-ghost roadmap-phase-add"
                    disabled={busy}
                    onClick={() => openAddForm(group.rawPhase)}
                  >
                    <Plus size={12} />
                    <span>Add to {group.name}</span>
                  </button>
                )}
              </div>

              <div className="roadmap-list">
                {group.items.map((item) => {
                  const isExpanded = expandedId === item.id;
                  const isEditing = editingId === item.id;
                  const isConfirmDelete = confirmDeleteId === item.id;

                  if (isEditing) {
                    return (
                      <form
                        key={item.id}
                        className="roadmap-form roadmap-item-edit"
                        onSubmit={(e) => void handleEditSubmit(e, item.id)}
                      >
                        <div className="roadmap-form-grid">
                          <input
                            type="text"
                            className="input"
                            value={editPhase}
                            disabled={busy}
                            onChange={(e) => setEditPhase(e.target.value)}
                            placeholder="Phase"
                            maxLength={80}
                            aria-label="Edit phase"
                          />
                          <select
                            className="input"
                            value={editStatus}
                            disabled={busy}
                            onChange={(e) => setEditStatus(e.target.value as RoadmapStatus)}
                            aria-label="Edit status"
                          >
                            <option value="pending">Pending</option>
                            <option value="in_progress">In progress</option>
                            <option value="done">Done</option>
                          </select>
                          <input
                            type="text"
                            className="input roadmap-form-title"
                            value={editTitle}
                            disabled={busy}
                            onChange={(e) => setEditTitle(e.target.value)}
                            placeholder="Item title..."
                            maxLength={200}
                            required
                            autoFocus
                            aria-label="Edit title"
                          />
                        </div>
                        <textarea
                          className="textarea"
                          rows={2}
                          value={editDetails}
                          disabled={busy}
                          onChange={(e) => setEditDetails(e.target.value)}
                          placeholder="Details..."
                          maxLength={4000}
                          aria-label="Edit details"
                        />
                        <div className="roadmap-form-actions">
                          <button
                            type="button"
                            className="btn"
                            disabled={busy}
                            onClick={() => setEditingId(null)}
                          >
                            <X size={13} />
                            <span>Cancel</span>
                          </button>
                          <button
                            type="submit"
                            className="btn btn-primary"
                            disabled={busy || !editTitle.trim()}
                          >
                            <Check size={13} />
                            <span>Save</span>
                          </button>
                        </div>
                      </form>
                    );
                  }

                  return (
                    <div
                      key={item.id}
                      className={`roadmap-item status-${item.status}`}
                      data-roadmap-id={item.id}
                    >
                      <div className="roadmap-item-row">
                        <button
                          type="button"
                          className={`roadmap-status-btn status-${item.status}`}
                          disabled={busy || room.archived}
                          onClick={() => void handleCycleStatus(item)}
                          title={`${STATUS_LABEL[item.status]} — click to advance`}
                          aria-label={`Status ${STATUS_LABEL[item.status]} for ${item.title}`}
                        >
                          {renderStatusIcon(item.status)}
                        </button>

                        <button
                          type="button"
                          className="roadmap-item-trigger"
                          onClick={() =>
                            setExpandedId((cur) => (cur === item.id ? null : item.id))
                          }
                          aria-expanded={isExpanded}
                        >
                          <span className="roadmap-item-title">{item.title}</span>
                          {item.details && !isExpanded && (
                            <span className="roadmap-item-preview">{item.details}</span>
                          )}
                        </button>

                        {!room.archived && (
                          <div className="roadmap-item-actions">
                            {isConfirmDelete ? (
                              <div className="roadmap-delete-confirm">
                                <button
                                  type="button"
                                  className="btn btn-danger roadmap-confirm-btn"
                                  disabled={busy}
                                  onClick={() => void handleRemove(item.id)}
                                >
                                  确认删除
                                </button>
                                <button
                                  type="button"
                                  className="btn roadmap-confirm-btn"
                                  disabled={busy}
                                  onClick={() => setConfirmDeleteId(null)}
                                >
                                  取消
                                </button>
                              </div>
                            ) : (
                              <>
                                <button
                                  type="button"
                                  className="icon-btn"
                                  disabled={busy}
                                  onClick={() => startEdit(item)}
                                  title="Edit item"
                                  aria-label={`Edit ${item.title}`}
                                >
                                  <Pencil size={13} />
                                </button>
                                <button
                                  type="button"
                                  className="icon-btn"
                                  disabled={busy}
                                  onClick={() => setConfirmDeleteId(item.id)}
                                  title="Remove item"
                                  aria-label={`Remove ${item.title}`}
                                >
                                  <Trash2 size={13} />
                                </button>
                              </>
                            )}
                          </div>
                        )}
                      </div>

                      {isExpanded && (
                        <div className="roadmap-item-details">
                          {item.details ? (
                            <div className="roadmap-item-details-body">{item.details}</div>
                          ) : (
                            <div className="roadmap-item-details-empty">No details provided.</div>
                          )}
                          <div className="roadmap-item-meta">
                            <span>Status: {STATUS_LABEL[item.status]}</span>
                            {item.updated_by && <span>Updated by {item.updated_by}</span>}
                            {item.updated_at && (
                              <span>{formatRoadmapTimestamp(item.updated_at)}</span>
                            )}
                          </div>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>
          ))}
        </div>
      )}
    </section>
  );
};
