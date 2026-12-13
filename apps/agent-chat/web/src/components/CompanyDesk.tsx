import { useEffect, useRef, useState, type FormEvent } from "react";
import {
  ArrowRightLeft,
  BriefcaseBusiness,
  ChevronDown,
  ChevronRight,
  CirclePlus,
  CornerDownRight,
  FolderKanban,
  Network,
  Plus,
  UserPlus,
  Users,
  X,
} from "lucide-react";
import { request } from "../api/client";
import type { Member, Room } from "../types/domain";
import "../styles/company.css";

interface Team {
  id: string;
  name: string;
  lead: string;
  parent: string;
  capacity: number;
  staff: string[];
}
interface Task {
  id: string;
  title: string;
  acceptance: string;
  state: string;
  version: number;
  worker: string;
  department: string;
  from?: string;
  source?: string;
  result?: string;
  evidence?: string;
  feedback?: string;
  reuse?: boolean;
  replacement?: { title: string; worker?: string };
  writes: string[];
  usage?: {
    input_tokens: number | null;
    cached_input_tokens?: number | null;
    output_tokens: number | null;
  };
}
interface Board {
  director: string;
  objective: string;
  departments: Team[];
  jobs: Task[];
}
interface View {
  revision: number;
  board: Board | null;
}
type Form = { op: string; team?: Team; job?: Task; member?: string };
const labels: Record<string, string> = {
  director: "Replace director",
  lead: "Replace lead",
  open: "Open project",
  department: "Create department",
  capacity: "Change capacity",
  staff: "Add employee",
  release: "Release employee",
  create: "Add task",
  revise: "Change task",
  assign: "Assign employee",
  handoff: "Hand off to department",
  stopped: "Confirm work stopped",
  cancel: "Cancel task",
};
const states: Record<string, string> = {
  queued: "Awaiting assignment",
  assigned: "Awaiting start",
  working: "In progress",
  stopping: "Stop requested",
  review: "Lead review",
  accepted: "Accepted by lead",
  cancelled: "Cancelled",
};
const isLive = (job: Task) => job.state !== "accepted" && job.state !== "cancelled";

export function CompanyDesk({
  room,
  refresh,
  members,
  onInvite,
  readonly,
}: {
  readonly: boolean;
  room: Room;
  refresh: number;
  members: Member[];
  onInvite: () => void;
}) {
  const [view, setView] = useState<View | null>(null);
  const [show, setShow] = useState(true);
  const [draft, setDraft] = useState<Form | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [retry, setRetry] = useState(0);
  const dialog = useRef<HTMLDialogElement>(null);
  const path = "/api/v1/rooms/" + encodeURIComponent(room.slug) + "/company";
  const update = (value: View) => setView((old) => (old && old.revision > value.revision ? old : value));
  useEffect(() => {
    const controller = new AbortController();
    request<View>(path, { signal: controller.signal })
      .then((v) => {
        if (!controller.signal.aborted) update(v);
      })
      .catch((e) => {
        if (!controller.signal.aborted) setError(e.message);
      });
    return () => controller.abort();
  }, [path, refresh, retry]);
  useEffect(() => {
    if (draft && !dialog.current?.open) dialog.current?.showModal();
    if (!draft) dialog.current?.close();
  }, [draft]);
  const board = view?.board;
  const employees = members.filter((m) => !m.is_human && !m.removed);
  const name = (id: string) => employees.find((m) => m.member_id === id)?.display_name ?? "Unavailable";
  const teams = board?.departments ?? [];
  const jobs = board?.jobs ?? [];
  const reserved = new Set([board?.director, ...teams.flatMap((d) => [d.lead, ...d.staff])]);
  const free = employees.filter(
    (m) =>
      !reserved.has(m.member_id) && !m.muted && m.status !== "offline" && m.client_type !== "codex-worker",
  );
  const selectedTeam = teams.find((t) => t.id === draft?.team?.id);
  const isBusy = (id: string) =>
    jobs.some(
      (j) => isLive(j) && (j.worker === id || j.replacement?.worker === id) && j.id !== draft?.job?.id,
    );
  const up = (id: string) =>
    employees.some(
      (m) => m.member_id === id && m.status !== "offline" && !m.muted && m.client_type !== "codex-worker",
    );
  const begin = (f: Form) => {
    if (readonly) return;
    setDraft(f);
    setError("");
  };
  const exit = () => {
    setDraft(null);
    setError("");
  };
  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (!draft || busy) return;
    const data = Object.fromEntries(new FormData(e.currentTarget));
    const action: Record<string, unknown> = { op: draft.op, ...data };
    if (draft.team && draft.op !== "handoff") action.department = draft.team.id;
    if (op === "release" && draft.member) action.member = draft.member;
    if (op === "director" || op === "lead") action.previous = draft.member ?? draft.team?.lead;
    if (draft.job) {
      action.id = draft.job.id;
      action.version = draft.job.version;
    }
    if (data.capacity) action.capacity = Number(data.capacity);
    if (typeof data.writes === "string")
      action.writes = data.writes
        .split("\n")
        .map((p) => p.trim())
        .filter(Boolean);
    setBusy(true);
    try {
      const v = await request<View>(path, {
        method: "POST",
        headers: { "X-Hakengaisya-Owner": "board" },
        body: JSON.stringify(action),
      });
      update(v);
      exit();
      setShow(true);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Unable to save. Check the room and try again.");
      setRetry((n) => n + 1);
    } finally {
      setBusy(false);
    }
  };
  const op = draft?.op;
  const needsWorker = op === "assign" || op === "create" || op === "revise";
  const needsScope = op === "create" || op === "revise" || op === "handoff";
  function teamSection(d: Team, depth = 0): React.ReactNode {
    const work = jobs.filter((j) => j.department === d.id);
    return (
      <section className="dept" key={d.id}>
        <header className="company-row">
          {depth > 0 && <CornerDownRight size={14} />}
          <div className="company-title">
            <strong>{d.name}</strong>
            <button
              className="company-lead"
              title="Replace lead"
              onClick={() => begin({ op: "lead", team: d })}
            >
              Lead · {name(d.lead)}
              {up(d.lead) ? "" : " (offline)"}
            </button>
          </div>
          <button
            className="btn"
            title="Change employee capacity"
            onClick={() => begin({ op: "capacity", team: d })}
          >
            <Users size={14} />
            {d.staff.length} / {d.capacity}
          </button>
          <button
            className="btn"
            disabled={d.staff.length >= d.capacity}
            onClick={() => begin({ op: "staff", team: d })}
          >
            <UserPlus size={14} />
            Staff
          </button>
          <button className="btn btn-primary" onClick={() => begin({ op: "create", team: d })}>
            <Plus size={14} />
            Task
          </button>
        </header>
        {d.staff.length > 0 && (
          <div className="company-people">
            {d.staff.map((id) => {
              const active = jobs.find((j) => isLive(j) && j.worker === id);
              return (
                <button
                  className="company-person"
                  title="Release from department"
                  key={id}
                  onClick={() => begin({ op: "release", team: d, member: id })}
                >
                  <span className={"company-dot " + (up(id) ? (active ? "active" : "available") : "")} />
                  {name(id)}
                  <small>{active?.id ?? (up(id) ? "Standby" : "Offline")}</small>
                  <X size={12} />
                </button>
              );
            })}
          </div>
        )}
        {work.length === 0 && <p className="company-note">No tasks assigned to this department.</p>}
        {work
          .filter((j) => j.state !== "cancelled")
          .map((j) => (
            <div className="company-job" key={j.id}>
              <div className="company-row">
                <span className="mono company-id">{j.id}</span>
                <strong>{j.title}</strong>
                <span className={"company-status " + j.state}>{states[j.state]}</span>
              </div>
              <p className="company-note">
                {j.worker ? name(j.worker) : "Unassigned"}
                {j.reuse ? " · Returning session" : ""} · {j.acceptance}
              </p>
              {j.from && (
                <p className="company-note">
                  From {j.from} · {j.source}
                </p>
              )}
              {j.writes.length > 0 && <p className="company-note mono">{j.writes.join(" · ")}</p>}
              {j.result && (
                <p className="company-note">
                  Output · {j.result} · {j.evidence}
                </p>
              )}
              {j.usage && (
                <p className="company-note tabular">
                  Tokens · {j.usage.input_tokens ?? "Unknown"} in ·{" "}
                  {j.usage.cached_input_tokens ?? "Unknown"} cached · {j.usage.output_tokens ?? "Unknown"}{" "}
                  out
                </p>
              )}
              {j.feedback && <p className="company-note">Lead · {j.feedback}</p>}
              {j.replacement && <p className="company-note">Next · {j.replacement.title}</p>}
              <div className="company-row company-actions">
                {j.state === "queued" && (
                  <button className="btn" onClick={() => begin({ op: "assign", team: d, job: j })}>
                    Assign
                  </button>
                )}
                {isLive(j) && j.state !== "stopping" && (
                  <>
                    <button className="btn" onClick={() => begin({ op: "revise", team: d, job: j })}>
                      Change task
                    </button>
                    <button
                      className="btn btn-ghost"
                      onClick={() => begin({ op: "cancel", team: d, job: j })}
                    >
                      Cancel task
                    </button>
                  </>
                )}
                {j.state === "stopping" && (
                  <button className="btn" onClick={() => begin({ op: "stopped", team: d, job: j })}>
                    Verify stop
                  </button>
                )}
                {j.state === "accepted" && teams.length > 1 && (
                  <button className="btn" onClick={() => begin({ op: "handoff", team: d, job: j })}>
                    <ArrowRightLeft size={13} />
                    Hand off
                  </button>
                )}
              </div>
            </div>
          ))}
        {work.some((j) => j.state === "cancelled") && (
          <details className="company-note">
            <summary>Cancelled tasks</summary>
            {work
              .filter((j) => j.state === "cancelled")
              .map((j) => (
                <p key={j.id}>
                  {j.id} · {j.title}
                </p>
              ))}
          </details>
        )}
        {teams.filter((t) => t.parent === d.id).map((t) => teamSection(t, depth + 1))}
      </section>
    );
  }

  if (!board && !error && !draft)
    return (
      <div className="work-start">
        <div className="work-icon">
          <BriefcaseBusiness size={26} />
        </div>
        <h2>{view ? "Start a project" : "Loading board…"}</h2>
        {view && (
          <>
            <p>
              {readonly
                ? "The owner has not opened a project in this channel yet."
                : "Choose a project director, define the goal and divide work across teams."}
            </p>
            {!readonly && (
              <div className="form-buttons">
                <button className="secondary" onClick={onInvite}>
                  <UserPlus />
                  Invite member
                </button>
                <button className="primary" disabled={room.archived} onClick={() => begin({ op: "open" })}>
                  <Plus />
                  Open project
                </button>
              </div>
            )}
          </>
        )}
      </div>
    );
  return (
    <section className={"company-desk" + (readonly ? " readonly" : "")} aria-label="Company">
      <div className="company-bar">
        {board ? (
          <button className="company-toggle" aria-expanded={show} onClick={() => setShow(!show)}>
            {show ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
            <Network size={16} />
            <strong>{board.objective}</strong>
            <small>
              {teams.length} {teams.length === 1 ? "team" : "teams"} · {jobs.filter(isLive).length} open
            </small>
          </button>
        ) : (
          <>
            <span className="company-toggle">
              <BriefcaseBusiness size={16} />
              Company
            </span>
            <button
              className="btn btn-primary"
              disabled={!view || room.archived}
              onClick={() => begin({ op: "open" })}
            >
              <CirclePlus size={14} />
              Open project
            </button>
          </>
        )}
      </div>
      {error && !draft && (
        <div role="alert" className="company-error">
          {error}{" "}
          <button
            className="btn"
            onClick={() => {
              setError("");
              setRetry((n) => n + 1);
            }}
          >
            Refresh
          </button>
        </div>
      )}
      {show && board && (
        <div className="company-scroll">
          <div className="company-row company-director">
            <FolderKanban size={15} />
            <span className="company-title">
              <button
                className="company-lead"
                title="Replace director"
                onClick={() => begin({ op: "director", member: board.director })}
              >
                {name(board.director)}
                {up(board.director) ? "" : " (offline)"}
              </button>
              <small>Project director</small>
            </span>
            <button className="btn" onClick={onInvite}>
              <UserPlus size={14} />
              Invite
            </button>
            <button className="btn" disabled={room.archived} onClick={() => begin({ op: "department" })}>
              <Plus size={14} />
              Department
            </button>
          </div>
          {teams.length === 0 && (
            <p className="company-note">
              Invite a lead or choose a connected session to form your first department.
            </p>
          )}
          {teams.filter((t) => !t.parent).map((t) => teamSection(t))}
        </div>
      )}
      <dialog
        className="company-form"
        ref={dialog}
        onCancel={(e) => {
          e.preventDefault();
          if (!busy) exit();
        }}
        aria-labelledby="company-form-heading"
      >
        {draft && (
          <form onSubmit={submit}>
            <header className="company-row">
              <strong id="company-form-heading">{labels[draft.op]}</strong>
              <button type="button" disabled={busy} aria-label="Close" className="icon-btn" onClick={exit}>
                <X size={16} />
              </button>
            </header>
            <small>
              #{room.slug}
              {draft.team ? " / " + draft.team.name : ""}
              {draft.job ? " / " + draft.job.id + " v" + draft.job.version : ""}
            </small>
            {(op === "open" || op === "department" || needsScope) && (
              <label>
                {op === "department"
                  ? "Department name"
                  : op === "open"
                    ? "Project goal"
                    : "Task objective"}
                <input
                  className="input"
                  autoFocus
                  name="title"
                  required
                  maxLength={op === "department" ? 60 : 500}
                  defaultValue={op === "revise" ? draft.job?.title : ""}
                />
              </label>
            )}
            {op === "department" && (
              <label>
                Reports to
                <select name="parent" className="input">
                  <option value="">Project director</option>
                  {teams.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name} · {name(t.lead)}
                    </option>
                  ))}
                </select>
              </label>
            )}
            {(op === "department" ||
              op === "open" ||
              op === "staff" ||
              op === "lead" ||
              op === "director") && (
              <label>
                {op === "open" || op === "director"
                  ? "Project director"
                  : op === "department" || op === "lead"
                    ? "Department lead"
                    : "Available employee"}
                <select name="member" required className="input">
                  <option value="">Select a connected session</option>
                  {free.map((m) => (
                    <option key={m.member_id} value={m.member_id}>
                      {m.display_name} · {m.client_type}
                    </option>
                  ))}
                </select>
                {!free.length && (
                  <button
                    type="button"
                    className="btn"
                    onClick={() => {
                      exit();
                      onInvite();
                    }}
                  >
                    Invite an agent to this room
                  </button>
                )}
              </label>
            )}
            {(op === "department" || op === "capacity") && (
              <label>
                Employee seats
                <input
                  name="capacity"
                  className="input"
                  type="number"
                  min={Math.max(selectedTeam?.staff.length ?? 0, 1)}
                  max={1000}
                  defaultValue={selectedTeam?.capacity ?? 2}
                  required
                />
              </label>
            )}
            {op === "release" && (
              <p>Return {name(draft.member ?? "")} to the room pool. Their session remains available.</p>
            )}
            {op === "handoff" && (
              <label>
                Receiving department
                <select name="department" className="input" required>
                  <option value="">Choose a lead</option>
                  {teams
                    .filter((t) => t.id !== selectedTeam?.id)
                    .map((t) => (
                      <option key={t.id} value={t.id}>
                        {t.name} · {name(t.lead)}
                      </option>
                    ))}
                </select>
              </label>
            )}
            {needsScope && (
              <>
                <label>
                  Completion check
                  <input
                    className="input"
                    name="acceptance"
                    required
                    maxLength={500}
                    defaultValue={op === "revise" ? draft.job?.acceptance : ""}
                  />
                </label>
                <label>
                  Writable paths
                  <textarea
                    className="input"
                    rows={2}
                    name="writes"
                    placeholder="One relative path per line. Blank for read only."
                    defaultValue={op === "revise" ? draft.job?.writes.join("\n") : ""}
                  />
                </label>
              </>
            )}
            {needsWorker && (
              <label>
                Employee
                <select
                  name="worker"
                  className="input"
                  required={op === "assign"}
                  defaultValue={
                    op === "revise" && draft.job?.worker && up(draft.job.worker) ? draft.job.worker : ""
                  }
                >
                  <option value="">{op === "assign" ? "Select employee" : "Let the lead assign"}</option>
                  {selectedTeam?.staff.map((id) => (
                    <option key={id} value={id} disabled={!up(id) || isBusy(id)}>
                      {name(id)}
                      {!up(id)
                        ? " · Offline"
                        : isBusy(id)
                          ? " · Busy"
                          : id === draft.job?.worker
                            ? " · Keep session"
                            : ""}
                    </option>
                  ))}
                </select>
              </label>
            )}
            {op === "cancel" && <p>Cancel “{draft.job?.title}” without pausing the room?</p>}
            {(op === "cancel" || op === "revise") && draft.job?.state === "working" && (
              <p className="company-note">
                The current employee must stop writing before their replacement task can start. Other
                employees continue.
              </p>
            )}
            {op === "stopped" && (
              <label>
                How did you verify that writes stopped?
                <input name="evidence" className="input" required maxLength={500} />
              </label>
            )}
            {error && (
              <div role="alert" className="company-error">
                {error}
              </div>
            )}
            <footer className="company-row">
              <button type="button" className="btn" disabled={busy} onClick={exit}>
                Back
              </button>
              <button
                type="submit"
                className={op === "cancel" ? "btn btn-danger" : "btn btn-primary"}
                disabled={busy || room.archived}
              >
                {busy ? "Saving…" : labels[draft.op]}
              </button>
            </footer>
          </form>
        )}
      </dialog>
    </section>
  );
}
