import { useEffect, useMemo, useState, type FormEvent } from "react";
import {
  ArrowUpRight,
  Check,
  CheckCheck,
  ChevronDown,
  ChevronRight,
  ClipboardList,
  Filter,
  Inbox,
  ListChecks,
  Menu,
  Plus,
  RefreshCw,
  Search,
  X,
} from "lucide-react";
import { APIError, api, request } from "../api/client";
import { canLead, teamAccess, workAccess, type WorkSeats } from "../workRoles";
import { isChatWorker, type Access, type Member, type Message, type RoadmapItem, type Room, type Server } from "../types/domain";
import { Dialog } from "./Workspace";
import { PolicyForm, readPolicy } from "./PeerReview";
import { RequirementsForm, readRequirements, requirementsLabel, type TaskRequirements } from "./TaskRequirements";
import { TaskWait, useTaskList } from "./TaskWait";
import { taskLabels, waitDescription, type WaitReason } from "../taskWait";
import { staffLabels } from "../workTopology";
import { DecisionQueue } from "./DecisionQueue";
import { TaskQuestions } from "./TaskQuestions";
import { personalQuestions } from "../taskQuestions";
import { decisionLabelsBySeat, visibleDecisions } from "../decisions";
import "../styles/tasks.css";

export type OpenWork = (room: string, id?: string) => void;
export type TaskOrigin = { room: string; item: RoadmapItem };
type Task = {
  wait?: WaitReason;
  requirements?: TaskRequirements;
  room: string;
  id: string;
  title: string;
  acceptance: string;
  state: string;
  version: number;
  goal_version?: number;
  department: string;
  department_name?: string;
  worker?: string;
  worker_name?: string;
  reviewer?: string;
  reviewer_name?: string;
  can_claim?: boolean;
  awaiting_lead?: boolean;
  waiting_for?: string[];
  blocked_by?: string;
  duplicate_of?: string;
  message_seq?: number;
  link_candidate?: { id: string; version: number; project_opening: number };
  roadmap?: { room: string; id?: string; item?: string; title?: string };
};
type Team = { id: string; name: string; lead: string; parent?: string };
type View = WorkSeats & {
  board: { director: string; departments: Team[]; goal_version?: number } | null;
  receipt?: { id: string; reused: boolean };
};
type Scope = { server: Server; rooms: Room[]; self?: Access; active: string; openWork: OpenWork };
const status: Record<string, string> = {
  queued: "Queued",
  assigned: "Assigned",
  working: "In progress",
  stopping: "Stopping",
  review: "In review",
  accepted: "Accepted",
  cancelled: "Cancelled",
};
const filters = ["Open", "For you", "Blocked", "Available", "Mine", "Review", "Closed"] as const;
type FilterName = (typeof filters)[number];
const taskKey = (task: Task) => task.room + "/" + task.id;
const describe = (e: unknown) => (e instanceof Error ? e.message : "Unable to load tasks.");
const scopeHeaders = (self?: Access): Record<string, string> =>
  self ? { "X-Hakengaisya-Member": "board" } : { "X-Hakengaisya-Owner": "board" };

export function TaskDesk({
  server,
  rooms,
  self,
  active,
  openWork,
  openList,
  openMessage,
  nav,
  close,
  revision,
  notify,
}: Scope & {
  openList: (slug: string) => void;
  openMessage: (slug: string, seq: number) => void;
  nav: () => void;
  close: () => void;
  revision: number;
  notify: (msg: string) => void;
}) {
  const [selected, select] = useState<FilterName>("Open");
  const [search, setSearch] = useState("");
  const [channel, setChannel] = useState("");
  const [open, expand] = useState("");
  const [busy, setBusy] = useState("");
  const [create, setCreate] = useState(false);
  const [linking, setLinking] = useState<Task>();
  const lists = rooms.filter(
    (r) =>
      r.server_id === server.id &&
      !r.archived &&
      r.channel_type === "roadmap" &&
      (!self || self.writable[r.slug]),
  );
  const [retry, reload] = useState(0);
  const projectRooms = useMemo(
    () =>
      rooms.filter(
        (r) =>
          r.server_id === server.id &&
          !r.archived &&
          !r.feed &&
          r.channel_type !== "roadmap" &&
          r.channel_type !== "announcement",
      ),
    [rooms, server.id],
  );
  const names = new Map(
    rooms.filter((r) => !r.archived && r.server_id === server.id).map((r) => [r.slug, r.title]),
  );
  const roomKey = projectRooms
    .map((r) =>
      [r.slug, r.paused, r.max_auto_turns > 0 && r.auto_turns_used >= r.max_auto_turns, r.online_count, r.open_question_count].join(
        "/",
      ),
    )
    .sort()
    .join(",");
  const canInspect = !self || self.role === "lead";
  const list = useTaskList<Task>(
    server.id, JSON.stringify([server.id, self?.id, self?.role, self?.seats, self?.work, self?.writable]),
    JSON.stringify([roomKey, revision, retry]), true, true,
  );
  const { tasks, cards, labels } = useMemo(() => {
    const rows = list?.decisions ?? [];
    if (!list?.seatNames) return {tasks:list?.tasks, cards:rows, labels:undefined};
    const labels = new Map(Object.entries(list.seatNames).map(([room,roster]) => [room,staffLabels(Object.entries(roster))]));
    return {tasks:list.tasks && taskLabels(list.tasks,labels), cards:decisionLabelsBySeat(rows,labels), labels};
  }, [list]);
  const decisions = visibleDecisions(cards, names, channel, search);
  const error = list?.error;
  const matches = (tasks ?? []).filter(
    (t) =>
      names.has(t.room) &&
      (!channel || t.room === channel) &&
      [t.id, t.title, t.department_name, t.worker_name, t.reviewer_name, canInspect ? t.wait?.on_name : "", names.get(t.room), t.message_seq && "#" + t.message_seq]
        .join(" ")
        .toLowerCase()
        .includes(search.trim().toLowerCase()),
  );
  const activeFilter = !canInspect && selected === "Blocked" ? "Open" : selected;
  const inFilter = (t: Task, filter: FilterName) => {
    const closed = t.state === "accepted" || t.state === "cancelled";
    if (filter === "For you") return false;
    if (filter === "Closed") return closed;
    if (closed) return false;
    if (filter === "Blocked") return !!(canInspect && t.wait && waitDescription(t.wait).blocked);
    if (filter === "Mine") return !!self && self.seats[t.room] === t.worker;
    if (filter === "Available") return self ? !!t.can_claim : t.state === "queued";
    if (filter === "Review") return t.state === "review";
    return true;
  };
  const visible = matches.filter((t) => inFilter(t, activeFilter));
  const personal = activeFilter === "For you";
  const follow = personalQuestions(list?.questions ?? [],tasks ?? [],names,self?.seats,channel,search,labels);
  const showQuestions = (activeFilter === "Open" || personal) && follow.length > 0;
  const showDecisions = (activeFilter === "Open" || personal) && decisions.length > 0;
  const canCreate =
    workAccess(self).plan && projectRooms.some((r) => !self || self.writable[r.slug]);
  async function claim(t: Task) {
    if (!self || !t.can_claim || busy) return;
    setBusy(taskKey(t));
    try {
      await request<View>("/api/v1/rooms/" + encodeURIComponent(t.room) + "/company", {
        method: "POST",
        headers: scopeHeaders(self),
        body: JSON.stringify({ op: "claim", id: t.id, version: t.version }),
      });
      notify("Claimed " + t.id + ". Start work from its project board.");
      openWork(t.room, t.id);
    } catch (e) {
      notify(describe(e));
      reload((n) => n + 1);
    } finally {
      setBusy("");
    }
  }
  return (
    <section className="tasks-desk" aria-label="Server tasks">
      <header>
        <button aria-label="Show servers and channels" className="plain small-only" onClick={nav}>
          <Menu />
        </button>
        <div className="task-emblem">
          <ListChecks size={20} />
        </div>
        <div className="task-heading">
          <small>{server.name}</small>
          <h1>Tasks</h1>
        </div>
        <button className="plain" aria-label="Refresh tasks" onClick={() => reload((n) => n + 1)}>
          <RefreshCw />
        </button>
        {canCreate && (
          <button className="primary" onClick={() => setCreate(true)}>
            <Plus />
            New task
          </button>
        )}
        <button className="plain" aria-label="Back to channel" title="Back to channel" onClick={close}>
          <X />
        </button>
      </header>
      <div className="task-layout">
        <div className="task-views" role="group" aria-label="Task filters">
          {filters
            .filter((f) => (self || f !== "Mine") && (canInspect || f !== "Blocked"))
            .map((f) => (
              <button key={f} aria-pressed={activeFilter === f} onClick={() => select(f)}>
                {!self && f === "Available" ? "Unassigned" : f}
                <span>{f === "For you" ? decisions.length + follow.length : matches.filter((t) => inFilter(t, f)).length}</span>
              </button>
            ))}
        </div>
        <div className="task-tools">
          <label>
            <Search size={16} />
            <input
              aria-label="Find tasks"
              type="search"
              placeholder="Find a task, person or decision"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </label>
          <label>
            <Filter size={14} />
            <select
              aria-label="Filter by project channel"
              value={channel}
              onChange={(e) => setChannel(e.target.value)}
            >
              <option value="">All project channels</option>
              {projectRooms.map((r) => (
                <option key={r.slug} value={r.slug}>
                  {r.title}
                </option>
              ))}
            </select>
          </label>
        </div>
        {error && (
          <p role="alert" className="task-alert">
            {error}
          </p>
        )}
        {!tasks && !error && <p role="status">Loading tasks…</p>}
        {showDecisions && (
          <DecisionQueue items={decisions} names={names} all={personal}
            showAll={() => select("For you")} openMessage={openMessage} openWork={openWork} />
        )}
        {showQuestions && <TaskQuestions rows={follow} all={personal} showAll={() => select("For you")}
          openMessage={openMessage} openWork={openWork} />}
        {tasks && !visible.length && !showDecisions && !showQuestions && (
          <div className="task-empty">
            <Inbox size={34} />
            <h2>
              {personal ? (search || channel ? "No matching requests" : "No requests waiting for you")
                : search || channel
                ? "No matching tasks"
                : activeFilter === "Open"
                  ? "No open tasks"
                  : activeFilter === "Blocked" ? "No blocked tasks" : "No tasks here"}
            </h2>
            <p>
              {search || channel
                ? "Try a different search or project channel."
                : personal ? "Questions, reviews and seat requests that need your response will appear here."
                : activeFilter === "Blocked" ? "Active turns and ordinary waits stay in Open."
                : activeFilter === "Available"
                  ? "Tasks appear here when your team has unassigned work you can claim."
                  : "Create work in a project channel or convert a roadmap item into a task."}
            </p>
            {!!(search || channel) && (
              <button
                className="secondary"
                onClick={() => {
                  setSearch("");
                  setChannel("");
                }}
              >
                Clear filters
              </button>
            )}
          </div>
        )}
        {visible.map((t) => {
          const key = taskKey(t),
            details = open === key;
          const source = t.roadmap?.room;
          const wait = canInspect ? t.wait : undefined;
          const summary = wait && waitDescription(wait);
          const channelInfo = projectRooms.find((r) => r.slug === t.room);
          const claimable =
            !!self &&
            !!self.writable[t.room] &&
            !!t.can_claim &&
            t.state === "queued" &&
            !!channelInfo &&
            !channelInfo.paused &&
            (!channelInfo.max_auto_turns || channelInfo.auto_turns_used < channelInfo.max_auto_turns);
          return (
            <article className="task-record" key={key}>
              <div className="task-record-head">
                <button
                  className="task-toggle"
                  aria-expanded={details}
                  onClick={() => expand(details ? "" : key)}
                >
                  {details ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
                  <span>
                    <span className="task-id">{t.id}</span> <strong>{t.title}</strong>
                    <small>
                      {names.get(t.room)} · {t.department_name || t.department} ·{" "}
                      {t.worker_name || t.worker || "Unassigned"} · Goal v{t.goal_version ?? 1}
                    </small>
                    {summary && !details && (
                      <small className="wait-summary" data-blocked={summary.blocked}>
                        {summary.reason}{wait?.on_name && " · " + wait.on_name}
                      </small>
                    )}
                  </span>
                </button>
                <div className="task-end">
                  <span className={"task-state " + t.state}>
                    {t.duplicate_of ? "Duplicate of " + t.duplicate_of
                      : t.waiting_for?.length ? "Needs " + t.waiting_for.join(", ")
                      : t.blocked_by ? "Waiting on " + t.blocked_by
                      : t.awaiting_lead ? "Awaiting lead" : (status[t.state] ?? t.state)}
                  </span>
                  {claimable ? (
                    <button className="primary" disabled={!!busy} onClick={() => void claim(t)}>
                      {busy === key ? "Claiming…" : "Claim"}
                    </button>
                  ) : (
                    <button
                      className="plain"
                      aria-label={"Open " + t.id + " in " + names.get(t.room)}
                      title="Open in Work"
                      onClick={() => openWork(t.room, t.id)}
                    >
                      <ArrowUpRight />
                    </button>
                  )}
                </div>
              </div>
              {details && (
                <div className="task-detail">
                  <TaskWait wait={wait} open={seq => openMessage(t.room, seq)} />
                  <p>
                    <CheckCheck size={16} />
                    <span>{t.acceptance}</span>
                  </p>
                  {t.requirements && <small>{requirementsLabel(t.requirements)}</small>}
                  {(t.reviewer_name || t.reviewer) && <small>Reviewer · {t.reviewer_name || t.reviewer}</small>}
                  {t.waiting_for?.map(id => (
                    <button key={id} className="secondary" onClick={() => openWork(t.room, id)}>
                      Open prerequisite {id}
                    </button>
                  ))}
                  {(t.duplicate_of || t.blocked_by) && (
                    <button className="secondary" onClick={()=>openWork(t.room,t.duplicate_of || t.blocked_by)}>
                      {t.duplicate_of ? "Open original " + t.duplicate_of : "Open blocking task " + t.blocked_by}
                    </button>
                  )}
                  <div>
                    <button className="secondary" onClick={() => openWork(t.room, t.id)}>
                      Open in Work
                      <ArrowUpRight />
                    </button>
                    {!!t.message_seq && (
                      <button className="secondary" onClick={() => openMessage(t.room, t.message_seq!)}>
                        Source message #{t.message_seq}
                        <ArrowUpRight />
                      </button>
                    )}
                    {!source && t.link_candidate && lists.length > 0 && (
                      <button className="secondary" onClick={() => setLinking(t)}>
                        <ClipboardList /> Link to roadmap
                      </button>
                    )}
                    {source && names.has(source) && (
                      <button className="secondary" onClick={() => openList(source)}>
                        <ClipboardList />
                        {t.roadmap?.title || names.get(source)}
                      </button>
                    )}
                  </div>
                </div>
              )}
            </article>
          );
        })}
      </div>
      {linking && (
        <LinkTask
          task={linking}
          lists={lists}
          close={() => setLinking(undefined)}
          linked={(title) => {
            setLinking(undefined);
            reload((n) => n + 1);
            notify("Linked " + linking.id + " to " + title);
          }}
        />
      )}
      {create && canCreate && (
        <TaskForm
          revision={revision}
          server={server}
          rooms={rooms}
          self={self}
          active={active}
          close={() => setCreate(false)}
          openWork={openWork}
          onSaved={(slug, id) => {
            setCreate(false);
            reload((n) => n + 1);
            select("Open");
            setSearch("");
            setChannel("");
            expand(slug + "/" + id);
            notify("Task saved in " + (names.get(slug) ?? slug));
          }}
        />
      )}
    </section>
  );
}

function LinkTask({
  task,
  lists,
  close,
  linked,
}: {
  task: Task;
  lists: Room[];
  close: () => void;
  linked: (title: string) => void;
}) {
  const [room, choose] = useState(lists[0]?.slug ?? "");
  const [items, setItems] = useState<RoadmapItem[]>();
  const [id, select] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [revision, reload] = useState(0);
  const allowed = lists.some((r) => r.slug === room);
  useEffect(() => {
    let cancelled = false;
    setItems(undefined);
    select("");
    setError("");
    if (allowed)
      void api
        .roadmap(room)
        .then((items) => {
          if (!cancelled) setItems(items.filter((item) => !item.archived_at && item.status !== "done"));
        })
        .catch((e) => {
          if (!cancelled) setError(describe(e));
        });
    return () => {
      cancelled = true;
    };
  }, [room, revision, allowed]);
  const chosen = items?.find((it) => it.id === id);
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!allowed || !chosen || !task.link_candidate || busy) return;
    setBusy(true);
    try {
      const result = await request<{ item: RoadmapItem }>(
        "/api/v1/rooms/" + encodeURIComponent(room) + "/roadmap/" + encodeURIComponent(chosen.id) + "/tasks",
        {
          method: "POST",
          body: JSON.stringify({
            room: task.room,
            existing: { ...task.link_candidate, expected_updated_at: chosen.updated_at },
          }),
        },
      );
      linked(result.item.title);
    } catch (e) {
      setError(describe(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog
      title="Link to roadmap"
      close={() => {
        if (!busy) close();
      }}
    >
      <form className="ws-fields task-form" onSubmit={submit}>
        <strong>
          {task.id} · {task.title}
        </strong>
        <label>
          Roadmap channel
          <select
            required
            disabled={busy}
            value={room}
            onChange={(e) => {
              choose(e.target.value);
              select("");
              setItems(undefined);
            }}
          >
            {lists.map((r) => (
              <option value={r.slug} key={r.slug}>
                {r.title}
              </option>
            ))}
          </select>
        </label>
        <label>
          Roadmap item
          <select
            required
            disabled={busy || !items?.length}
            value={id}
            onChange={(e) => select(e.target.value)}
          >
            <option value="">
              {items ? (items.length ? "Choose an item" : "No active items") : "Loading items..."}
            </option>
            {items?.map((it) => (
              <option key={it.id} value={it.id}>
                {it.phase ? it.phase + " / " : ""}
                {it.title}
              </option>
            ))}
          </select>
        </label>
        {chosen && (
          <p>
            {chosen.title} · {chosen.tasks?.length ?? 0} linked tasks
          </p>
        )}
        <p>
          {task.state === "accepted"
            ? "This task is already accepted. Linking it may complete and archive the item immediately."
            : "This item will follow the task through review and acceptance."}{" "}
          A task can be linked to one checklist round.
        </p>
        {!allowed && <p role="alert">Roadmap access changed. Reopen Tasks to refresh.</p>}
        {error && (
          <p role="alert">
            {error}{" "}
            <button type="button" className="secondary" onClick={() => reload((n) => n + 1)}>
              Refresh items
            </button>
          </p>
        )}
        <footer>
          <button type="button" className="secondary" disabled={busy} onClick={close}>
            Cancel
          </button>
          <button className="primary" disabled={busy || !allowed || !chosen}>
            <Check /> Link task
          </button>
        </footer>
      </form>
    </Dialog>
  );
}

export function TaskForm({
  revision,
  server,
  rooms,
  self,
  active,
  origin,
  message,
  openWork,
  close,
  onSaved,
}: Scope & {
  revision: number;
  origin?: TaskOrigin;
  message?: Message;
  close: () => void;
  onSaved: (room: string, id: string) => void;
}) {
  const choices = rooms.filter(
    (r) =>
      (!message || message.room_slug === r.slug) &&
      r.server_id === server.id &&
      !r.archived &&
      !r.feed &&
      r.channel_type !== "roadmap" &&
      r.channel_type !== "announcement" &&
      (!self || self.writable[r.slug]),
  );
  const access = workAccess(self);
  const eligibleTeams = (board: View["board"]) => {
    const teams = board?.departments ?? [];
    if (!self) return teams;
    const actor = self.seats[slug];
    return teams.filter((d) => teamAccess(access, d.lead === actor,
      actor === (d.parent ? teams.find((t) => t.id === d.parent)?.lead : board?.director)).plan);
  };
  const [slug, choose] = useState(
    choices.find((r) => r.slug === active)?.slug ??
      choices.find((r) => r.channel_type === "work")?.slug ??
      choices[0]?.slug ??
      "",
  );
  const [view, setView] = useState<View>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [team, setTeam] = useState("");
  const [lead, setLead] = useState("");
  const [leaders, setLeaders] = useState<Member[]>([]);
  const [peers, setPeers] = useState<Member[]>([]);
  const [title, setTitle] = useState(origin?.item.title ?? "");
  const [requestID] = useState(() => message ? "chat-" + message.id + "-" + crypto.randomUUID() : "");
  const [afterCancel, setAfterCancel] = useState<string>();
  const path = "/api/v1/rooms/" + encodeURIComponent(slug) + "/company";
  useEffect(() => {
    if (!slug) return;
    const cancel = new AbortController();
    setView(undefined);
    setError("");
    void request<View>(path, { signal: cancel.signal })
      .then(async (v) => {
        if (cancel.signal.aborted) return;
        const { members } = await api.listMembers(slug);
        if (cancel.signal.aborted) return;
        const connected = members.filter((m) => !m.is_human && !m.muted && !m.removed &&
          m.status !== "offline" && !isChatWorker(m.client_type));
        setPeers(connected.filter((m) => !v.review_seats || v.review_seats.includes(m.member_id)));
        if (!self && !v.board) {
          const candidates = connected.filter((m) => canLead(v, m.member_id));
          setLeaders(candidates);
          setLead((previous) => previous
            ? candidates.find((m) => m.member_id === previous)?.member_id ?? ""
            : candidates.length === 1 ? candidates[0]!.member_id : "");
        }
        setView(v);
        const teams = eligibleTeams(v.board);
        const mine = teams.find((d) => d.lead === self?.seats[slug]);
        setTeam((previous) => previous
          ? teams.find((d) => d.id === previous)?.id ?? ""
          : mine?.id ?? teams[0]?.id ?? "");
      })
      .catch((e) => {
        if (!cancel.signal.aborted) setError(describe(e));
      });
    return () => cancel.abort();
  }, [path, slug, self?.id, revision]);
  const teams = eligibleTeams(view?.board ?? null);
  const firstTeam =
    !!view && !view.board?.departments.length && (!self || !view.board || view.board.director === self.seats[slug]);
  const needsLead = !self && !!view && !view.board;
  const ready = access.plan && (teams.some((d) => d.id === team) || (firstTeam && (!needsLead || !!lead)));
  const held = choices.find((r) => r.slug === slug);
  const locked =
    !!held && (held.paused || (held.max_auto_turns > 0 && held.auto_turns_used >= held.max_auto_turns));
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy || locked || !held || !view || !ready) return;
    const data = new FormData(e.currentTarget);
    const acceptance = String(data.get("acceptance") ?? "").trim();
    const writes = String(data.get("writes") ?? "")
      .split("\n")
      .map((line) => line.trim())
      .filter(Boolean);
    const base = {
      title: title.trim(),
      goal_version: view.board?.goal_version ?? 1,
      requirements: readRequirements(data),
      constraints: String(data.get("constraints") ?? "").split("\n").map(line => line.trim()).filter(Boolean),
      acceptance,
      writes,
      department: team || undefined,
      member: needsLead ? lead : undefined,
      review_policy: readPolicy(data),
    };
    if (!title.trim() || !acceptance) {
      setError("Enter a task objective and acceptance criteria.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const endpoint = origin
        ? "/api/v1/rooms/" +
          encodeURIComponent(origin.room) +
          "/roadmap/" +
          encodeURIComponent(origin.item.id) +
          "/tasks"
        : path;
      const result = await request<View & { id?: string; task?: { id: string } }>(endpoint, {
        method: "POST",
        headers: scopeHeaders(self),
        body: JSON.stringify(
          origin ? { ...base, room: slug, after_cancel: afterCancel } : message ? {
            ...base, op: "create", request_id: requestID,
            message_source: { room: message.room_slug, seq: message.seq, id: message.id,
              created_at: message.created_at, edited_at: message.edited_at || undefined },
          } : { ...base, op: "create" },
        ),
      });
      onSaved(slug, result.id ?? result.receipt?.id ?? result.task?.id ?? "");
    } catch (e) {
      if (origin && e instanceof APIError && e.code === "TASK_CANCELLED") setAfterCancel(e.hint);
      setError(describe(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog
      title={origin ? "Create task from list" : message ? "Create task from message" : "New task"}
      close={() => {
        if (!busy) close();
      }}
    >
      <form
        className="ws-fields task-form"
        onSubmit={submit}
        onChange={() => {
          if (afterCancel) {
            setAfterCancel(undefined);
            setError("");
          }
        }}
      >
        {origin && <p>From {origin.item.title}</p>}
        {message && (
          <div className="task-source">
            <strong>#{message.room_slug} · Message #{message.seq} · {message.author_name}</strong>
            <blockquote>{message.content || "Attachment only"}</blockquote>
            <small>Write the objective and check below. The task links to this message without copying its text or files.</small>
          </div>
        )}
        <label>
          Project channel
          <select value={slug} required onChange={(e) => {
            choose(e.target.value);
            setTeam("");
            setLead("");
            setPeers([]);
          }} disabled={busy || !!message}>
            {!choices.length && <option value="">No eligible channels</option>}
            {choices.map((r) => (
              <option value={r.slug} key={r.slug}>
                {r.title}
              </option>
            ))}
          </select>
        </label>
        {!!teams.length && (
          <label>
            Department
            <select value={team} required onChange={(e) => setTeam(e.target.value)} disabled={busy}>
              {!team && <option value="">Select a department</option>}
              {teams.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.name}
                </option>
              ))}
            </select>
          </label>
        )}
        {needsLead && leaders.length > 0 && (
          <label>
            Project lead
            <select value={lead} required disabled={busy} onChange={(e) => setLead(e.target.value)}>
              <option value="" disabled>
                Select a connected lead
              </option>
              {leaders.map((m) => (
                <option key={m.member_id} value={m.member_id}>
                  {m.display_name}
                </option>
              ))}
            </select>
          </label>
        )}
        {firstTeam && (!needsLead || !!leaders.length) && (
          <small>Creates a Delivery team and queues the task for a member to claim.</small>
        )}
        {view && !ready && (!needsLead || !leaders.length) && (
          <div className="task-setup">
            <p>
              {needsLead
                ? "Connect an eligible lead in this channel before creating its first task."
                : "Ask the project director to set up your department."}
            </p>
            <button
              type="button"
              className="secondary"
              onClick={() => {
                close();
                openWork(slug);
              }}
            >
              Open Work
              <ArrowUpRight />
            </button>
          </div>
        )}
        {locked && <p role="alert">Work is on hold in this channel.</p>}
        <label>
          Task objective
          <input
            required
            value={title}
            disabled={busy}
            onChange={(e) => setTitle(e.target.value)}
            maxLength={500}
            placeholder="Describe the deliverable"
          />
        </label>
        <RequirementsForm />
        <label>
          Acceptance criteria
          <textarea
            required
            name="acceptance"
            defaultValue={origin?.item.delivery_check}
            disabled={busy}
            maxLength={500}
            rows={3}
            placeholder="How should the reviewer verify it?"
          />
        </label>
        <label>
          Task constraints (optional)
          <textarea
            name="constraints"
            rows={2}
            disabled={busy}
            maxLength={6011}
            placeholder="One rule per line. Include only rules this task needs."
          />
        </label>
        <label>
          Write scope
          <textarea
            rows={2}
            name="writes"
            disabled={busy}
            placeholder="One path per line. Leave blank for read-only work."
          />
        </label>
        <PolicyForm key={slug} employees={peers} />
        {error && <p role="alert">{error}</p>}
        <footer>
          <button type="button" className="secondary" disabled={busy} onClick={close}>
            Cancel
          </button>
          <button className="primary" disabled={!held || busy || locked || !view || !ready || !title.trim()}>
            <Check />
            {busy ? "Saving…" : afterCancel ? "Create replacement" : "Create task"}
          </button>
        </footer>
      </form>
    </Dialog>
  );
}
