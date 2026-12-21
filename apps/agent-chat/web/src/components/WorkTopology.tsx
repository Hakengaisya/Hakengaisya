import { useEffect, useMemo, useRef, useState, type RefObject } from "react";
import {
  ArrowUpRight, ChevronRight, CircleDashed, Clock3, GitBranch, Menu, MessageCircleQuestion, Network, Radio,
  RefreshCw, Search, UserRound, UsersRound, X,
} from "lucide-react";
import { request } from "../api/client";
import { waitDescription } from "../taskWait";
import { messageAge } from "../messageTime";
import { workRoles } from "../workRoles";
import { blockerTarget, describePlan, earlierPlanGoal, type BlockerTarget } from "../upcomingWork";
import type { Server } from "../types/domain";
import {
  accountForOtherChannels, ahead, box, closed, deliveryMatches, dependencies, earlierGoal, followUpIntent, handoffTeams, jobKey, listenerState, pendingFollowUp, plansByEmployee, queuedIntent, releaseIntent, reportingLine, reservationLabel, revisionIntent, seatIntent, seatKey, sourceLinks, staffCapacity, staffIntent, statusText, summarize, taskState, upcomingRows, waitLinks, wakeReceipt,
  type Department, type Employee, type Job, type Model, type Project, type TopologyIntent, type Snapshot, type State, type TopologyTarget,
} from "../workTopology";
import "../styles/work-topology.css";
import { ProjectViews } from "./ProjectViews";
import { projectSnapshot, type ProjectView } from "../projectViews";

type Props = {
  target?: TopologyTarget;
  openMessage: (room: string, seq: number) => void;
  openChecklist: (room: string, item: string) => void;
  openUsage: (project: string) => void;
  openHistory: (project: string) => void;
  owner: boolean;
  server: Server; revision: number; refresh: RefObject<(() => void) | undefined>;
  nav: () => void; close: () => void; openWork: (room: string, id?: string | BlockerTarget, change?: TopologyIntent) => void;
};

function useTopology({ server, revision, refresh }: Props) {
  const [data, setData] = useState<Snapshot>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [updated, setUpdated] = useState<Date>();
  const reload = useRef<() => void>(() => {});
  useEffect(() => {
    let timer: number | undefined;
    let pending = false;
    const controller = new AbortController();
    let loading = false;
    const schedule = () => {
      if (timer === undefined) timer = window.setTimeout(() => { timer = undefined; void load(); }, 450);
    };
    async function load() {
      if (controller.signal.aborted || document.hidden) return;
      if (loading) { pending = true; return; }
      loading = true;
      setBusy(true);
      try {
        const next = await request<Snapshot>("/api/v1/work-topology?server_id=" + encodeURIComponent(server.id),
          { cache: "no-store", signal: controller.signal });
        if (controller.signal.aborted) return;
        if (next.server_id !== server.id) throw new Error("Server changed. Refresh work topology.");
        setData(next);
        setUpdated(new Date());
        setError("");
      } catch (err) {
        if (controller.signal.aborted) return;
        setData(undefined);
        setUpdated(undefined);
        setError(err instanceof Error ? err.message : "Unable to load work topology.");
      } finally {
        loading = false;
        if (!controller.signal.aborted) {
          setBusy(false);
          if (pending) { pending = false; schedule(); }
        }
      }
    }
    reload.current = load;
    refresh.current = schedule;
    const poll = window.setInterval(load, 15000);
    document.addEventListener("visibilitychange", schedule);
    window.addEventListener("focus", schedule);
    return () => {
      refresh.current = undefined;
      controller.abort();
      window.clearInterval(poll);
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", schedule);
      window.removeEventListener("focus", schedule);
    };
  }, [server.id, refresh]);
  useEffect(() => { refresh.current?.(); }, [refresh, revision, server.id]);
  const applyView = (view: ProjectView) => {
    setData(prev => prev && prev.server_id === view.server_id ? { ...prev,
      projects:[...(prev.projects ?? []).filter(p => p.id !== view.id),view] } : prev);
    refresh.current?.();
  };
  return { data, busy, updated, error, reload, applyView };
}

type PickNode = (key: string) => void;
const personKey = (p: Employee) => "employee:" + p.id;
const taskKey = (j: Job) => "task:" + jobKey(j);
const teamKey = (p: Project, d: Department) => "department:" + seatKey(p.room, d.id);
const roomKey = (p: Project) => "room:" + p.room;
const reason = (j: Job) => {
  const t = j.task;
  if (j.missingExecution) return "Execution role required to start";
  if (j.missingReview) return "Reviewer lacks review access";
  if (t.retired_inputs?.length && (!t.wait || t.wait.reason === "inputs_pending")) {
    return t.retired_inputs.some(ref => ref.reason === "stopping") ? "Stop pending" : "Retired input";
  }
  if (t.wait) return waitDescription(t.wait).reason;
  if (j.project.held) return "Channel on hold";
  if (t.blocked_by) return "Write scope held by " + t.blocked_by;
  if (t.duplicate_of) return "Duplicate of " + t.duplicate_of;
  if (t.waiting_for?.length) return "Needs " + t.waiting_for.join(", ");
  return j.blocked ? "Employee unavailable" : "";
};
const views = { teams: "Reporting tree", people: "People", tasks: "Task dependencies" };
type View = keyof typeof views;
const flags = ["working", "assigned", "blocked", "queued", "review", "idle"] as const;
type Filter = typeof flags[number] | "";

function Badge({ state }: { state: State }) {
  return <span className="wt-state" data-state={state}>{statusText[state]}</span>;
}

function JobLine({ job, pick, selected }: { job: Job; pick: PickNode; selected?: string }) {
  const { task, project } = job;
  return <button className="wt-job" aria-pressed={selected === taskKey(job)} onClick={() => pick(taskKey(job))}>
    <span className="wt-code">{task.id}</span><span className="wt-truncate" title={task.title}>{task.title}</span>
    {earlierGoal(project,task) && <span className="wt-goal-tag">Goal v{task.goal_version}</span>}
    <Badge state={taskState(job)} />
    {job.blocked && <small>{reason(job)}</small>}
    <span className="wt-sr">{project.title}</span>
  </button>;
}

type Plot = {
  project: Project; model: Model; jobs: Job[]; pick: PickNode; selected: string;
};

function PreparedList({ project, rows, openWork }: {
  project: Project; rows: ReturnType<typeof upcomingRows>; openWork: Props["openWork"];
}) {
  if (!rows.length) return null;
  const ready = rows.filter(row => row.ready).length;
  return <section className="wt-upcoming" aria-label="Upcoming work">
    <div><Clock3 size={15}/><strong>Upcoming work</strong>
      <small>{ready} ready · {rows.length - ready} held</small>
    </div>
    {rows.map(({item, team, worker, ready, reservedElsewhere}, index) => {
      const { label, hint } = describePlan(item);
      const target = blockerTarget(project.room, item, project.tasks);
      return <button key={index} onClick={() => openWork(project.room, target)} title={hint}>
        <span><strong>{item.title}</strong><small>{team} · {worker}</small>
          {earlierPlanGoal(item) && <small className="wt-plan-goal">{earlierPlanGoal(item)}</small>}
          {reservedElsewhere && <small className="wt-reserved">Reserved in another channel</small>}
        </span>
        <span data-ready={ready && !reservedElsewhere}>{ready && reservedElsewhere ? "Ready here" : label}{item.task && " · " + item.task}</span>
        <ArrowUpRight size={15} /><span className="wt-sr">{target ? "Open " + target.id + " in Work" : "Open in Work"}</span>
      </button>;
    })}
  </section>;
}

function ReportingTree({ project: p, model, jobs, pick, selected }: Plot) {
  const jobsByTeam = (id: string) => jobs.filter(j => j.task.department === id);
  const member = (id: string, title: string, department?: string) => {
    const person = model.lookup(p, id);
    const seat = person?.seats.find(s => s.room === p.room);
    const assigned = jobs.filter(j => j.task.department === department && j.task.worker === id);
    return <div className="wt-member" key={id}>
      <button className="wt-line" disabled={!person} aria-pressed={!!person && selected === personKey(person)}
        onClick={() => person && pick(personKey(person))}>
        <UserRound size={14} /><span className="wt-truncate" title={model.name(p,id)}>{model.name(p,id)}</span>
        <small>{title}</small>
        {seat?.listener_active && <Radio size={14} className="wt-radio" aria-label="Listening" />}
        {person && <Badge state={person.state} />}
      </button>
      {assigned.map(j => <JobLine key={j.task.id} job={j} pick={pick} selected={selected} />)}
    </div>;
  };
  const seen = new Set<string>();
  const team = (d: Department) => {
    if (seen.has(d.id)) return null;
    seen.add(d.id);
    const local = jobsByTeam(d.id);
    const ids = new Set([d.lead,...d.staff]);
    const blockers = local.filter(j => j.blocked).length;
    const staffing = staffCapacity(p,d,model);
    return <li key={d.id}>
      <button className="wt-line wt-dept" aria-pressed={selected === teamKey(p,d)} onClick={() => pick(teamKey(p,d))}>
        <UsersRound size={16} /><strong className="wt-truncate">{d.name}</strong>
        <small>{staffing.assigned}/{d.capacity ?? "?"} staff · {staffing.available} available · {local.length} open</small>
        {!!d.requested_capacity && <small data-state="assigned">Seats requested</small>}
        {blockers > 0 && <small data-state="blocked">{blockers} blocked</small>}
      </button>
      <ul>
        {[...ids].map(id => <li key={id}>{member(id, id === d.lead ? "Lead" : "Staff", d.id)}</li>)}
        {local.filter(j => !ids.has(j.task.worker)).map(j => <li key={j.task.id}>
          <JobLine job={j} pick={pick} selected={selected} />
        </li>)}
        {p.departments.filter(child => child.parent === d.id).map(team)}
      </ul>
    </li>;
  };
  const roots = p.departments.filter(d => !d.parent).map(team);
  const others = p.departments.filter(d => !seen.has(d.id)).map(team);
  const ungrouped = model.people.flatMap(person => person.seats
    .filter(s => s.room === p.room && p.director !== s.member_id &&
      !p.departments.some(d => d.lead === s.member_id || d.staff.includes(s.member_id)))
    .map(s => s.member_id));
  return <div className="wt-tree">
    {p.director && <div className="wt-director">{member(p.director, "Director")}</div>}
    <ul>{roots}{others}
      {jobs.filter(j => !p.departments.some(d => d.id === j.task.department)).map(j => <li key={j.task.id}>
        <JobLine job={j} pick={pick} selected={selected} />
      </li>)}
      {ungrouped.length > 0 && <li><details open={!p.departments.length}>
        <summary>Outside departments · {ungrouped.length}</summary>
        {ungrouped.map(id => member(id, "Member"))}
      </details></li>}
    </ul>
  </div>;
}

function TaskMap({ project, model, jobs, pick, selected }: Plot) {
  const { nodes, links, width, height } = dependencies(jobs);
  const [zoom, setZoom] = useState(1);
  return <>
    <div className="wt-map-tools">
      <span>Input</span><span>Handoff</span><span>Conflict</span>
      {links.some(l => l.type === "replacement") && <span className="wt-replacement-key">Replacement</span>}
      <button aria-label="Zoom out" disabled={zoom < .65} onClick={() => setZoom(zoom - .2)}>−</button>
      <button aria-label="Reset zoom" onClick={() => setZoom(1)}>{Math.round(zoom * 100)}%</button>
      <button aria-label="Zoom in" disabled={zoom > 1.35} onClick={() => setZoom(zoom + .2)}>+</button>
    </div>
    <div className="wt-scroll" tabIndex={0} aria-label={project.title + " task graph"}>
      <div style={{ width: width * zoom, height: height * zoom, position: "relative", overflow: "hidden" }}>
        <div className="wt-plot" style={{ width, height, transform: "scale(" + zoom + ")" }}>
          <svg width={width} height={height} aria-hidden="true">
            {links.map(({ from, to, type }, i) => {
              const a = nodes.get(from)!, b = nodes.get(to)!;
              const x = a.x + box.width, y = a.y + box.height / 2, end = b.y + box.height / 2;
              const path = b.x - x > box.dx ? "M" + x + " " + y + " h15 V" + (a.y + box.height + 10) +
                " H" + (b.x - 15) + " V" + end + " H" + b.x :
                "M" + x + " " + y + " C" + (x + 28) + " " + y + " " + (b.x - 28) + " " + end + " " + b.x + " " + end;
              return <g key={i} data-edge={type}>
                <path d={path} /><path d={`M${b.x - 6} ${end - 4} l5 4 -5 4`} />
              </g>;
            })}
          </svg>
          {[...nodes.values()].map(({ x, y, job: j }) => <button key={j.task.id} className="wt-node"
            style={{ left: x, top: y, width: box.width, height: box.height }}
            aria-pressed={selected === taskKey(j)} onClick={() => pick(taskKey(j))}>
            <span><span className="wt-code">{j.task.id}</span>
              {earlierGoal(project,j.task) && <span className="wt-goal-tag">Goal v{j.task.goal_version}</span>}<Badge state={taskState(j)} /></span>
            <strong title={j.task.title}>{j.task.title}</strong>
            <small className="wt-truncate">{model.name(project,j.task.worker)}{j.blocked && " · " + reason(j)}</small>
          </button>)}
        </div>
      </div>
    </div>
  </>;
}

function Inspector({ model, data, channel, selected, pick, openWork, openMessage, openChecklist, owner, employeePlans }: {
  employeePlans: ReturnType<typeof plansByEmployee>;
  channel: string;
  openChecklist: Props["openChecklist"];
  openMessage: Props["openMessage"];
  owner: boolean;
  model: Model; data: Snapshot; selected: string; pick: PickNode; openWork: Props["openWork"];
}) {
  const person = model.people.find(row => personKey(row) === selected);
  const plans = person ? employeePlans.get(person.id) ?? [] : [];
  const job = model.jobs.find(j => taskKey(j) === selected);
  const room = job?.project ?? data.rooms.find(p => roomKey(p) === selected ||
    p.departments.some(d => teamKey(p,d) === selected));
  const dept = room?.departments.find(d => teamKey(room,d) === selected);
  const task = job?.task;
  const {question,notice} = task ? waitLinks(task) : {};
  const {message,checklist} = task ? sourceLinks(task) : {};
  const section = (label: string, jobs: Job[]) => jobs.length > 0 && <>
    <h4>{label} · {jobs.length}</h4>
    {jobs.map(j => <div className="wt-detail-item" key={jobKey(j)}>
      <small>{j.project.title} · {j.task.id}</small>
      <button onClick={() => pick(taskKey(j))}>{j.task.title}<ChevronRight size={14} /></button>
      <Badge state={taskState(j)} />
      {j.blocked && <p>{reason(j)}</p>}
    </div>)}
  </>;
  const seatLink = (project: Project, id: string, label = model.name(project,id)) => {
    const employee = model.lookup(project,id);
    return <button disabled={!employee} onClick={() => employee && pick(personKey(employee))}>{label}</button>;
  };
  const reporting = (p: Project, team: string, member?: string) => {
    const {steps,complete} = reportingLine(p,team,member);
    return <div className="wt-reporting">
      <h4>Reporting line</h4>
      {steps.length > 0 && <ol className="wt-reporting-line">
        {steps.map((step,index) => <li key={step.member}>
          <small>{step.role}{step.team ? " · " + step.team.name : ""}
            {index === 1 && member && " · Direct supervisor"}</small>
          {seatLink(p,step.member)}
        </li>)}
      </ol>}
      {!complete && <small>Current reporting line unavailable beyond this point.</small>}
    </div>;
  };
  const handoff = room && task && handoffTeams(room,task);
  if (!person && !room) return null;
  const local = model.jobs.filter(j => j.project === room);
  const revision = room && task && revisionIntent(owner,data.server_id,room,task);
  const assign = room && task && queuedIntent(data.server_id,room,task);
  const ask = room && task && followUpIntent(data.server_id,room,task);
  const pending = task && pendingFollowUp(task);
  const successor = task && local.find(j => j.task.prior?.id === task.id);
  const active = local.filter(j => !closed(j.task) && (!dept || j.task.department === dept.id));
  const staffing = room && dept && staffCapacity(room,dept,model);
  const seats = room && dept && seatIntent(data.server_id,room,dept);
  const staff = room && dept && staffIntent(data.server_id,room,dept);
  const inputs = (id: string) => local.filter(j => j.task.id === id);
  return <aside className="wt-inspector" aria-label="Selection details">
    <div className="wt-detail-header">
      <small>{person ? "Employee" : task ? room?.title + " · " + task.id + " v" + task.version : dept ? "Department" : "Project"}</small>
      <button aria-label="Close details" className="plain" onClick={() => pick("")}><X size={16} /></button>
    </div>
    <h3>{person ? model.personName(person,channel) : task?.title ?? dept?.name ?? room?.title}</h3>
    {person && <>
      <Badge state={person.state} />
      {person.state === "idle" && <p>No execution reserved in visible channels.</p>}
      {person.reservedElsewhere && <p>Reserved in another visible channel outside this view.</p>}
      {person.state === "active" && <p>Client activity without an executing task.</p>}
      {section("Execution", person.execution)}
      {section("Awaiting review", person.submitted)}
      {section("Reviews due", person.reviews)}
      {plans.length > 0 && <section className="wt-person-plans" aria-label="Upcoming work">
        <h4>Upcoming work · {plans.length}</h4>
        <small>Planned work does not reserve a seat.</small>
        {plans.map(({project, item, team, ready, reservedElsewhere}, i) => {
          const {label, hint} = describePlan(item);
          const target = blockerTarget(project.room,item,project.tasks);
          return <div className="wt-detail-item" key={i}>
            <small>{project.title} · {team}</small>
            <strong>{item.title}</strong>
            {earlierPlanGoal(item) && <small className="wt-plan-goal">{earlierPlanGoal(item)}</small>}
            <span data-ready={ready && !reservedElsewhere}>{ready && reservedElsewhere ? "Ready here" : label}</span>
            {reservedElsewhere && <small>Reserved in another channel</small>}
            <button type="button" title={hint} onClick={() => openWork(project.room,target)}
              aria-label={`${target ? "Open " + target.id : "Open board"} in Work · ${project.title} · ${item.title}`}>
              {target ? "Open " + target.id + " in Work" : "Open in Work"}<ArrowUpRight size={14}/>
            </button>
          </div>;
        })}
      </section>}
      <h4>Channel seats · {person.seats.length}</h4>
      {person.seats.map(s => {
        const p = data.rooms.find(r => r.room === s.room);
        if (!p) return null;
        const wake = wakeReceipt(s);
        const roles = p.departments.filter(d => d.lead === s.member_id || d.staff.includes(s.member_id));
        return <div key={s.room} className="wt-detail-item">
          <button onClick={() => pick(roomKey(p))}>{p.title}<ChevronRight size={14} /></button>
          {model.name(p,s.member_id) !== model.personName(person,channel) && <small>{model.name(p,s.member_id)}</small>}
          <small>{listenerState(s)}
            {p.held && " · On hold"}{s.muted && s.status === "offline" && " · Muted"}{s.muted && s.listener_active && " · Listening"}
            {s.chat_only ? " · Chat only" : !s.can_execute && " · No execution role"}</small>
          {wake && <div className="wt-wake" data-check={wake.needsCheck}>
            <strong>{wake.label}</strong>
            {wake.recorded && <small title={wake.recorded}>{messageAge(wake.recorded,Date.now())}</small>}
            {wake.link ? <button onClick={() => openMessage(s.room,wake.link!)}>
              {wake.link === wake.seq ? "Open wake notice" : "Open question"} #{wake.link}<ArrowUpRight size={13}/>
            </button> : <small>Source unavailable</small>}
            {wake.needsCheck && <small>Check the original client before retrying.</small>}
          </div>}
          {s.work_roles && !s.chat_only && <div className="wt-roles">
            <small>Work roles</small>
            {s.work_roles.length ? <ul aria-label={"Work roles in " + p.title}>
              {workRoles.map(({role,label,hint}) => <li key={role} data-granted={s.work_roles?.includes(role)} title={hint}>
                <span>{label}</span><small>{s.work_roles?.includes(role) ? "Granted" : "None"}</small>
              </li>)}
            </ul> : <span>No Work roles</span>}
            <small>Team position and task policy still apply.</small>
          </div>}
          {s.delivery && <div className="wt-delivery" data-gap={ahead(s)}>
            <span>Delivered #{s.delivery.delivered} · Read #{s.delivery.read}</span>
            {ahead(s) && <small>Delivery is ahead of reading. Check for a reply or a Work receipt before retrying.</small>}
          </div>}
          {p.director === s.member_id && <p>Director</p>}
          {roles.map(d => <div key={d.id}>
            <button onClick={() => pick(teamKey(p,d))}>{d.name} · {d.lead === s.member_id ? "Lead" : "Staff"}</button>
            {reporting(p,d.id,s.member_id)}
          </div>)}
        </div>;
      })}
    </>}
    {room && <>
      {task && job ? <>
        <Badge state={taskState(job)} />
        {job.blocked && <p>Work state · {statusText[task.state]}</p>}
        <p>Worker · {seatLink(room, task.worker)}</p>
        {!!task.goal_version && <div className="wt-goal" data-earlier={earlierGoal(room,task)}>
          <strong>Task goal v{task.goal_version}</strong>
          {!!room.goal_version && room.goal_version !== task.goal_version && <> · Current v{room.goal_version}</>}
          {earlierGoal(room,task) && <p>This task keeps its earlier requirements until explicitly revised.</p>}
          {task.change_pending && !!task.next_goal_version && <small>Proposed replacement · Goal v{task.next_goal_version}</small>}
        </div>}
        {pending && <button className="wt-pending" onClick={() => openMessage(room.room,pending.seq)}>
          {pending.count} awaiting reply · Open #{pending.seq}<ArrowUpRight size={14}/>
        </button>}
        {(assign || ask || revision) && <div className="wt-actions">
          {assign && <button className="wt-assign" onClick={() => openWork(room.room,task.id,assign)}>
            Assign employee<UserRound size={14}/>
          </button>}
          {ask && <button className="wt-ask" onClick={() => openWork(room.room,task.id,ask)}>
            Follow up<MessageCircleQuestion size={14}/>
          </button>}
          {revision && <button className="wt-change" onClick={() => openWork(room.room,task.id,revision)}>
            Change task<ArrowUpRight size={15} />
          </button>}
        </div>}
        {task.state === "stopping" && <section className="wt-revision" data-pending="true">
          <strong>Waiting for stop confirmation</strong>
          {task.change_pending && <p>Proposed employee · {seatLink(room,task.replacement ?? "")}</p>}
          <small>Wait for the current employee to stop writing. Other employees can continue.</small>
        </section>}
        {task.prior && <section className="wt-revision">
          <strong>Replaces {task.prior.id} v{task.prior.version}</strong>
          <p>Change #{task.prior.revision}{task.prior.stop_revision ? " · Stop confirmed #" + task.prior.stop_revision : ""}</p>
          {task.prior.worker && <p>Previous employee · {seatLink(room,task.prior.worker)}</p>}
          {task.prior.worker && task.worker && <small>{task.worker !== task.prior.worker ? "Different employee" :
            task.prior.same_conversation ? "Same employee and conversation assigned" : "Same employee · Conversation continuity unconfirmed"}</small>}
        </section>}
        {successor && <button onClick={() => pick(taskKey(successor))}>Inspect replacement {successor.task.id}<ChevronRight size={14}/></button>}
        {task.state === "review" && <p>Review · {task.peer_review ? "Independent peers" : seatLink(room,task.reviewer)}</p>}
        {room.departments.filter(d => d.id === task.department).map(d =>
          <button key={d.id} onClick={() => pick(teamKey(room,d))}>{d.name}<ChevronRight size={14} /></button>)}
        {(message || checklist) && <section className="wt-sources" aria-label="Task sources">
          {message && <button onClick={() => openMessage(room.room,message.seq)}>
            Source message #{message.seq}<ArrowUpRight size={14}/>
          </button>}
          {message?.changed && <small>Edited after capture. Check the assigned brief in Work.</small>}
          {checklist && <button onClick={() => openChecklist(checklist.room,checklist.item)}>
            Open checklist item<ArrowUpRight size={14}/>
          </button>}
        </section>}
        {reason(job) && <div className="wt-hint">
          <strong>{reason(job)}</strong>
          {task.wait?.since && <p title={task.wait.since}>{messageAge(task.wait.since, Date.now())}</p>}
          {job.missingReview ? <p>Check the assigned reviewer's Work roles with the owner. This delivery still needs a decision.</p>
            : job.missingExecution ? <p>Restore the execution role or reassign this task to an eligible employee.</p>
            : task.wait?.next && !(task.retired_inputs?.length && task.wait.reason === "inputs_pending") && <p>{task.wait.next}</p>}
          {task.wait && <div className="wt-wait-next">
            <small>{waitDescription(task.wait).step}
              {task.wait.on && <> · {seatLink(room,task.wait.on)}</>}
            </small>
            {question && <button onClick={() => openMessage(room.room,question)}>
              <MessageCircleQuestion size={15} />Open question #{question}
            </button>}
            {notice && notice !== pending?.seq ? <button onClick={() => openMessage(room.room,notice)}>
              Notice #{notice} · {waitDescription(task.wait).notice}
            </button> : task.wait.notice && <small>{waitDescription(task.wait).notice}</small>}
          </div>}
        </div>}
        {task.retired_inputs?.map(ref => {
          const stopping = ref.reason === "stopping" ? local.find(item => item.task.id === (ref.stopping_task ?? ref.id) &&
            item.task.department === task.department && item.task.state === "stopping") : undefined;
          const candidate = ref.reason === "cancelled" && ref.replacement ? local.find(item => item.task.id === ref.replacement &&
            item.task.department === task.department && !["cancelled","stopping"].includes(item.task.state)) : undefined;
          return <div className="wt-retired" key={ref.id}>
            <strong>{stopping?.task.id ?? ref.id} · {ref.reason === "stopping" ? "Stop pending" :
              ref.reason === "missing" ? "Input unavailable" : "Cancelled input"}</strong>
            {stopping && stopping.task.id !== ref.id && <p>Original input {ref.id} was cancelled.</p>}
            <p>{ref.reason === "stopping" ? "Wait for the employee to confirm the stop." :
              candidate ? "The original dependency remains in place. Review the replacement before changing this task in Work."
              : "A lead must replace or remove this input in Work."}</p>
            {stopping && <button onClick={() => pick(taskKey(stopping))}>Inspect {stopping.task.id}<ChevronRight size={14}/></button>}
            {candidate && <button onClick={() => pick(taskKey(candidate))}>
              Review replacement {candidate.task.id}<ChevronRight size={14} />
            </button>}
          </div>;
        })}
        {reporting(room,task.department,task.worker)}
        {handoff && <div className="wt-handoff">
          <h4>Handoff responsibility</h4>
          <small>Current team leads</small>
          <p>From {handoff.from.name} · {seatLink(room,handoff.from.lead)}</p>
          <p>To {handoff.to.name} · {seatLink(room,handoff.to.lead)}</p>
          {task.state === "queued" && <small>The receiving lead manages assignment.</small>}
        </div>}
        {section("Inputs", local.filter(j => task.depends_on.includes(j.task.id)))}
        {section("Handed off from", inputs(task.from))}
        {section("Write conflict", inputs(task.blocked_by ?? ""))}
        {section("Duplicate of", inputs(task.duplicate_of ?? ""))}
        {section("Downstream", local.filter(j => j.task.depends_on.includes(task.id) || j.task.from === task.id))}
      </> : <>
        <p>{dept ? "Lead" : "Director"} · {seatLink(room, dept?.lead ?? room.director)}</p>
        {dept && staffing && <section className="wt-staff">
          <h4>Staff capacity</h4>
          <strong>{staffing.assigned} of {dept.capacity ?? "unknown"} staff seats</strong>
          <small>Lead excluded from staff count</small>
          <dl>
            <div><dt>Available</dt><dd>{staffing.available}</dd></div>
            <div><dt>Reserved</dt><dd>{staffing.reserved}</dd></div>
            <div><dt>Unavailable</dt><dd>{staffing.assigned - staffing.available - staffing.reserved}</dd></div>
            <div><dt>Vacant</dt><dd>{staffing.vacant ?? "—"}</dd></div>
          </dl>
          <p>{staffing.queued} queued · {staffing.review} in review</p>
          {!!dept.requested_capacity && <p className="wt-capacity-request">Requested total · {dept.requested_capacity} seats</p>}
          {(seats || staff) && <div className="wt-actions">
            {staff && <button className="wt-add" onClick={() => openWork(room.room,dept.id,staff)}>
              Add employee<UserRound size={14}/>
            </button>}
            {seats && <button className="wt-seats" onClick={() => openWork(room.room,dept.id,seats)}>
              {{capacity:"Change capacity",request_capacity:"Request seats",review_capacity:"Review request",
                withdraw_capacity:"Withdraw request"}[seats.operation]}<ArrowUpRight size={14}/>
            </button>}
          </div>}
          <small>A vacant seat needs an employee. Reviews can still reserve write paths.</small>
        </section>}
        {dept && reporting(room,dept.id,dept.lead)}
        {dept && dept.staff.length > 0 && <><h4>Staff</h4>
          {dept.staff.map(id => {
            const release = releaseIntent(data.server_id,room,dept,id);
            const employee = model.lookup(room,id);
            const label = model.name(room,id);
            return <div key={id} className="wt-staff-row">
              {seatLink(room,id,label)}
              {employee && release && <button className="wt-release" aria-label={"Release " + label + " from " + dept.name}
                onClick={() => openWork(room.room,dept.id,release)}>Release…<ArrowUpRight size={13}/></button>}
            </div>;
          })}</>}
        {room.departments.filter(d => d.parent === (dept?.id ?? "")).map(d =>
          <button key={d.id} onClick={() => pick(teamKey(room,d))}>{d.name}<ChevronRight size={14} /></button>)}
        {section("Open work", active)}
        {!active.length && <p>No open tasks here.</p>}
      </>}
      <button className="wt-open" onClick={() => openWork(room.room,task?.id ?? dept?.id)}>
        {task ? "Open " + task.id + " in Work" : dept ? "Open department in Work" : "Open Work"}<ArrowUpRight size={15} />
      </button>
    </>}
  </aside>;
}

function TopologyBody({ data: snapshot, target, openWork, openMessage, openChecklist, openHistory, openUsage, owner, applyView }: {
  openChecklist: Props["openChecklist"];
  openMessage: Props["openMessage"];
  target: Props["target"];
  openHistory: Props["openHistory"];
  openUsage: Props["openUsage"];
  data: Snapshot; openWork: Props["openWork"]; owner: boolean; applyView: (view: ProjectView) => void;
}) {
  const [project, setProject] = useState(() => target?.project ?? "");
  const selectedView = snapshot.projects?.find(p => p.id === project);
  const data = useMemo(() => projectSnapshot(snapshot,project), [snapshot,project]);
  const model = useMemo(() => {
    const current = summarize(data, w => waitDescription(w).blocked);
    if (project) accountForOtherChannels(current, summarize(snapshot, w => waitDescription(w).blocked));
    return current;
  }, [data,snapshot,project]);
  const [view, setView] = useState<View>("teams");
  const [channel, setChannel] = useState(() => target?.channel ?? "");
  const [filter, setFilter] = useState<Filter>("");
  const [delivery, setDelivery] = useState("");
  const [attention, setAttention] = useState<"" | "questions" | "earlier" | "ready" | "held">("");
  const plansOnly = attention === "ready" || attention === "held";
  const questionsOnly = attention === "questions";
  const earlierOnly = attention === "earlier";
  const [search, setSearch] = useState("");
  const [selected, pick] = useState(() => target ? (target.departmentTarget ? "department:" : "task:") + seatKey(target.room,target.id) : "");
  const layout = useRef<HTMLDivElement>(null);
  const selectedMatch = useRef("");
  const selectProject = (id: string) => {
    setProject(id); setChannel(""); pick(""); setSearch(""); setFilter(""); setDelivery(""); setAttention("");
  };
  useEffect(() => {
    if (project && !selectedView) selectProject("");
    else if (channel && !data.rooms.some(r => r.room === channel)) { setChannel(""); pick(""); }
  },[project, selectedView, channel, data.rooms]);
  useEffect(() => {
    const current = model.jobs.find(j => taskKey(j) === selected);
    const previous = selectedMatch.current;
    const matched = current && ((attention === "questions" && waitLinks(current.task).question) ||
      (attention === "earlier" && earlierGoal(current.project,current.task)));
    selectedMatch.current = matched ? selected : "";
    if (!selected.startsWith("task:")) return;
    if (attention && previous === selected && !matched) {
      pick("");
      return;
    }
    if (current) return;
    const next = model.jobs.find(j => j.task.prior && selected === "task:" + seatKey(j.project.room,j.task.prior.id));
    if (next) pick(taskKey(next));
  }, [selected,model,attention]);
  const choose = (key: string) => {
    pick(key);
    if (key) requestAnimationFrame(() => layout.current?.querySelector(".wt-inspector")?.scrollTo(0,0));
  };
  const match = (...parts: string[]) => parts.join(" ").toLowerCase().includes(search.trim().toLowerCase());
  const projects = data.rooms.filter(p => !channel || p.room === channel);
  const local = model.jobs.filter(j => !channel || j.project.room === channel);
  const open = local.filter(j => !closed(j.task));
  const people = model.people.filter(p => p.seats.some(s => !channel || channel === s.room));
  const counts = (state: Filter) => state === "idle" ? people.filter(p => p.state === "idle").length :
    open.filter(j => state === "blocked" ? j.blocked : j.task.state === state && (state !== "working" || !j.blocked)).length;
  const matchesJob = (j: Job) => match(j.task.title,j.task.id,j.project.title,j.project.room,
    j.project.departments.find(d => d.id === j.task.department)?.name ?? "",model.name(j.project,j.task.worker),
    model.name(j.project,j.task.reviewer),j.task.wait?.on_name ?? "",reason(j));
  const waiting = open.filter(j => waitLinks(j.task).question && matchesJob(j));
  const earlier = open.filter(j => earlierGoal(j.project,j.task) && matchesJob(j));
  const employeePlans = useMemo(() => plansByEmployee(
    data.rooms.filter(p => !channel || p.room === channel), model
  ), [model, data.rooms, channel]);
  const visible = people.filter(p => deliveryMatches(p.seats,channel,delivery) && (!filter || p.state === filter) &&
    (match(model.personName(p,channel), statusText[p.state], reservationLabel(p,employeePlans.get(p.id))) ||
      employeePlans.get(p.id)?.some(({item, team, worker, ready, reservedElsewhere}) =>
        match(item.title,item.department,team,worker,ready ? "ready" : "held",describePlan(item).label,earlierPlanGoal(item),
          item.task ?? "",reservedElsewhere ? "Reserved in another channel" : "")) ||
      [...p.execution,...p.submitted,...p.reviews].some(j => (!channel || j.project.room === channel) && matchesJob(j)) ||
      projects.some(r => p.seats.some(s => s.room === r.room && (match(r.title, r.room, model.name(r,s.member_id)) ||
        r.departments.some(d => (d.lead === s.member_id || d.staff.includes(s.member_id)) && match(d.name)))))));
  const upcoming = projects.map(p => ({
    project:p,
    rows: view === "teams" ? upcomingRows(p,model).filter(({item, team, worker, ready, reservedElsewhere}) =>
      match(p.title,p.room,item.title,item.department,team,worker,ready ? "ready" : "held",describePlan(item).label,earlierPlanGoal(item),
        item.task ?? "",reservedElsewhere ? "Reserved in another channel" : "")) : [],
  }));
  const planned = upcoming.flatMap(({rows}) => rows);
  const readyCount = planned.filter(row => row.ready).length;
  const plots = upcoming.flatMap(({project:p, rows}) => {
    if (view === "people") return [];
    const tasks = local.filter(j => j.project === p);
    const live = tasks.filter(j => !closed(j.task));
    const seats = people.filter(row => row.seats.some(s => s.room === p.room));
    if (view === "teams") {
      const briefs = plansOnly ? rows.filter(row => row.ready === (attention === "ready")) : rows;
      if (!briefs.length && (plansOnly || !(project || p.director || p.departments.length || live.length || seats.length) ||
        !(match(p.title, p.room) || p.departments.some(d => match(d.name)) ||
          live.some(matchesJob) || seats.some(row => match(model.personName(row,p.room)))))) return [];
      return [{ project:p, jobs:live, briefs }];
    }
    const focus = tasks.filter(j => (!questionsOnly || waitLinks(j.task).question) && (!earlierOnly || earlierGoal(p,j.task)) && matchesJob(j) && (!filter || (filter === "blocked" ? j.blocked :
      filter === j.task.state && (filter !== "working" || !j.blocked))));
    if (!focus.length) return [];
    const adjacent = new Set(focus.flatMap(({ task:t }) => [t.id,...t.depends_on,t.from,t.blocked_by,t.duplicate_of,...(t.retired_inputs ?? []).map(ref => ref.stopping_task ?? ref.replacement)]));
    return [{project:p, jobs:tasks.filter(j => adjacent.has(j.task.id)), briefs:[]}];
  });
  const changeView = (v: View) => {
    setView(v);
    setAttention("");
    setFilter("");
    setDelivery("");
    pick("");
  };
  return <div className="wt-body" ref={layout}>
    <div className="task-views" role="group" aria-label="Topology views">
      {(Object.keys(views) as View[]).map(k => <button key={k} aria-pressed={k === view}
        onClick={() => changeView(k)}>{views[k]}</button>)}
    </div>
    <ProjectViews data={snapshot} openHistory={openHistory} openUsage={openUsage} owner={owner} active={project} select={selectProject}
      saved={view => { applyView(view); selectProject(view.id); }} />
    <div className="wt-summary" role="group" aria-label="Filter by work state">
      {flags.map(k => <button key={k} data-state={k} aria-pressed={filter === k}
        title={k === "idle" ? "Employees without an execution reservation" : "Open tasks · " + statusText[k]}
        onClick={() => { changeView(k === "idle" ? "people" : "tasks"); setFilter(k === filter ? "" : k); }}>
        <strong>{counts(k)}</strong>{statusText[k]}
      </button>)}
    </div>
    <div className="task-tools">
      <label><Search size={15}/><input aria-label="Search work topology" type="search" value={search}
        placeholder="Search this view" onChange={e => { setSearch(e.target.value); pick(""); }} /></label>
      {view === "people" && <label><select aria-label="Delivery status" value={delivery}
        onChange={e => {setDelivery(e.target.value);pick("");}}>
        <option value="">All statuses</option>
        {people.some(p => p.seats.some(s => s.delivery)) && <option value="gap">Delivery ahead of read</option>}
        {people.some(p => p.seats.some(s => s.delivery)) && <>
          <option value="wake">Unread wake notices</option>
          <option value="check">Check resume outcome</option>
        </>}
        <option value="listening">Listening</option>
        <option value="no_wait">No active wait</option>
        <option value="offline">Offline</option>
        <option value="muted">Muted</option>
      </select></label>}
      <label><select aria-label="Filter by channel" value={channel} onChange={e => { setChannel(e.target.value); pick(""); }}>
        <option value="">All channels</option>
        {data.rooms.map(p => <option value={p.room} key={p.room}>{p.title}</option>)}
      </select></label>
    </div>
    <div className="wt-layout">
      <div className="wt-content">
        <div className="wt-meta"><span>{people.length} {people.length === 1 ? "person" : "people"} · {open.length} open {open.length === 1 ? "task" : "tasks"}</span>
          {(planned.length > 0 || plansOnly) && <div className="wt-upcoming-filters" role="group" aria-label="Filter upcoming work">
            <span>Upcoming</span>
            {(["ready","held"] as const).map(status => <button key={status} aria-pressed={attention === status}
              onClick={() => { pick(""); setAttention(attention === status ? "" : status); }}>
              {status === "ready" ? readyCount : planned.length - readyCount} {status}
            </button>)}
          </div>}
          {(waiting.length > 0 || questionsOnly) && <button className="wt-questions" aria-pressed={questionsOnly}
            onClick={() => {
              changeView("tasks");
              setAttention(questionsOnly ? "" : "questions");
              const only = waiting.length === 1 ? waiting[0] : undefined;
              if (!questionsOnly && only) choose(taskKey(only));
            }}>
            <MessageCircleQuestion size={15}/>{waiting.length} {waiting.length === 1 ? "task awaiting an answer" : "tasks awaiting answers"}
          </button>}
          {(earlier.length > 0 || earlierOnly) && <button className="wt-earlier" aria-pressed={earlierOnly}
            onClick={() => {
              changeView("tasks");
              setAttention(earlierOnly ? "" : "earlier");
              const only = earlier.length === 1 ? earlier[0] : undefined;
              if (!earlierOnly && only) choose(taskKey(only));
            }}>
            {earlier.length} {earlier.length === 1 ? "task on an earlier goal" : "tasks on earlier goals"}
          </button>}
          <small>{view === "tasks" ? "Includes linked inputs" : "Availability across visible channels"}</small></div>
        {view === "people" ? visible.map(p => {
          const plans = employeePlans.get(p.id) ?? [];
          const ready = plans.filter(row => row.ready).length;
          const reservation = reservationLabel(p,plans);
          return <button key={p.id} className="wt-person" onClick={() => choose(personKey(p))} aria-pressed={selected === personKey(p)}>
            <span className="wt-symbol">{Array.from(p.name)[0]}</span>
            <span className="wt-name"><strong>{model.personName(p,channel)}</strong><small>{p.seats.length} {p.seats.length === 1 ? "channel" : "channels"}
              {deliveryMatches(p.seats,channel,"listening") && " · Listening"}</small>
              {deliveryMatches(p.seats,channel,"check") ? <small className="wt-gap-label">Check resume outcome</small>
                : deliveryMatches(p.seats,channel,"gap") ? <small className="wt-gap-label">Delivery ahead of read</small>
                : deliveryMatches(p.seats,channel,"wake") && <small>Unread wake notice</small>}</span>
            <span className="wt-work">
              {p.execution.map(j => <span key={jobKey(j)}>{j.project.title} · {j.task.id} {j.task.title}
                {j.blocked && <small>{reason(j)}</small>}</span>)}
              {p.submitted.length > 0 && <small>{p.submitted.length} submitted for review</small>}
              {p.reviews.length > 0 && <small>{p.reviews.length} {p.reviews.length === 1 ? "review" : "reviews"} due</small>}
              {plans.length > 0 && <small className="wt-plan-count"><Clock3 size={13} aria-hidden/>Upcoming · {ready} ready{ready > 0 && reservation ? " here" : ""} · {plans.length - ready} held</small>}
              {reservation && <small className="wt-person-reserved">{reservation}</small>}
              {!reservation && !p.execution.length && !p.submitted.length && !p.reviews.length && !plans.length && <small>No open assignments</small>}
            </span>
            <Badge state={p.state} /><ChevronRight size={15} />
          </button>;
        }) : plots.map(({project:p, jobs, briefs}) => {
            const props = { project:p, model, jobs, pick:choose, selected };
            const n = jobs.filter(j => !closed(j.task)).length;
            return <section className="wt-room" key={p.room} aria-label={p.title}>
              <button className="wt-heading" aria-pressed={selected === roomKey(p)} onClick={() => choose(roomKey(p))}>
                {view === "teams" ? <Network size={17}/> : <GitBranch size={17}/>}
                <strong className="wt-truncate">{p.title}</strong>
                {!!p.goal_version && p.goal_version > 1 && <small>Goal v{p.goal_version}</small>}
                {p.held && <small data-state="blocked">On hold</small>}
                <small>{n} open</small><ChevronRight size={15} />
              </button>
              <PreparedList project={p} rows={briefs} openWork={openWork} />
              {!plansOnly && (view === "teams" ? <ReportingTree {...props} /> : <TaskMap {...props} />)}
              {view === "teams" && !briefs.length && !p.director && !p.departments.length && !n && <small className="project-no-work">No active board in this channel</small>}
            </section>;
          })}
        {!(view === "people" ? visible.length : plots.length) && <div className="task-empty">
          <CircleDashed /><h2>{filter || search || delivery || attention ? "No matches" : view === "people" ? "No employees" : "No visible work"}</h2>
          {(filter || search || channel || delivery || attention) && <button onClick={() => {setSearch(""); setChannel(""); setFilter(""); setDelivery(""); setAttention("");pick("");}}>Clear filters</button>}
        </div>}
      </div>
      <Inspector key={selected} employeePlans={employeePlans} channel={channel} openChecklist={openChecklist} openMessage={openMessage} owner={owner} model={model} data={data} selected={selected} pick={choose}
        openWork={(room,id,change) => openWork(room,id,change && {...change,project,channel})} />
    </div>
  </div>;
}

export default function WorkTopology(props: Props) {
  const { data, busy, updated, error, reload, applyView } = useTopology(props);
  return <section className="tasks-desk work-topology" aria-label="Work topology">
    <header>
      <button className="plain small-only" aria-label="Show servers and channels" onClick={props.nav}><Menu /></button>
      <div className="task-emblem"><Network size={20}/></div>
      <div className="task-heading"><small>{props.server.name}</small><h1>Work topology</h1></div>
      {updated && <small className="wt-updated">Updated {updated.toLocaleTimeString()}</small>}
      <button className="plain" aria-label="Refresh work topology" disabled={busy} onClick={() => reload.current()}><RefreshCw /></button>
      <button className="plain" aria-label="Back to channel" onClick={props.close}><X /></button>
    </header>
    {error && <p className="wt-error" role="alert">{error}</p>}
    {!error && !data && <p className="wt-error" role="status">Loading work topology…</p>}
    {data && <TopologyBody data={data} target={props.target} openChecklist={props.openChecklist} openMessage={props.openMessage} openWork={props.openWork} openHistory={props.openHistory} openUsage={props.openUsage} owner={props.owner} applyView={applyView} />}
  </section>;
}
