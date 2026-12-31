import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from "react";
import {
  ArrowRightLeft,
  BriefcaseBusiness,
  ChevronDown,
  ChevronRight,
  CirclePlus,
  CornerDownRight,
  FolderKanban,
  MessageCircleQuestion,
  Network,
  RefreshCw,
  Plus,
  UserPlus,
  Users,
  X,
} from "lucide-react";
import { request } from "../api/client";
import { ProjectPlan } from "./ProjectPlan";
import type { ConfirmedPlan } from "../projectPlan";
import { canExecute, canLead, teamAccess, workAccess, type WorkSeats } from "../workRoles";
import { isChatWorker, type Access, type Member, type Room } from "../types/domain";
import { TaskWait, useTaskList } from "./TaskWait";
import { WorkComparison } from "./WorkComparison";
import { matchesAssignment, matchesSeats, staffLabels, type AssignmentIntent, type SeatIntent, type TopologyIntent } from "../workTopology";
import { UpcomingWork } from "./UpcomingWork";
import { GoalImpact, PlanImpact } from "./PlanImpact";
import { currentBlocker, trackWorkJump, type BlockerTarget } from "../upcomingWork";
import { currentWait, type ListedJob } from "../taskWait";
import "../styles/company.css";
import { TaskFollowUps, followUpBlocker, sessionLabel, type FollowUp } from "./TaskFollowUp";
import { AssignmentEvidence } from "./AssignmentEvidence";
import { reviewReservation, reviewWaitLabel } from "../assignmentEvidence";
import { changeImpact, latestReplacement } from "../changeImpact";
import { RequirementsForm, requirementsLabel, readRequirements, type TaskRequirements } from "./TaskRequirements";
import {
  ReviewHistory,
  FailedCheck,
  ReviewMeter,
  Reviewers,
  PolicyForm,
  readPolicy,
  reviewRequirements,
  peersPending,
  type ReviewData,
} from "./PeerReview";
import { DeliveryRequest, DeliveryStatus, type Delivery } from "./DeliveryApproval";
import { DisputeDesk } from "./DisputeDesk";
import { GoalFields, GoalHistory, takeGoal, type Goal } from "./ProjectGoal";
import { competingReviewer, proposalTaskActions, type Dispute, type SpikeTask } from "../disputes";

interface SeatRequest {
  revision: number;
  requested_by: string;
  supervisor: string;
  current: number;
  requested: number;
  reason: string;
}
interface Team {
  id: string;
  name: string;
  lead: string;
  parent: string;
  capacity: number;
  capacity_revision?: number;
  capacity_request?: SeatRequest;
  capacity_decision?: SeatRequest & {
    decision: "approved" | "declined" | "withdrawn" | "superseded";
    by: string;
    decided_revision: number;
    note?: string;
  };
  staff: string[];
}
interface Task extends ReviewData {
  requirements?: TaskRequirements;
  id: string;
  title: string;
  acceptance: string;
  state: string;
  version: number;
  goal_version?: number;
  worker: string;
  depends_on?: string[];
  waiting_for?: string[];
  blocked_by?: string;
  review_holds?: Record<string,string>;
  duplicate_of?: string;
  constraints?: string[];
  reviewer?: string;
  department: string;
  from?: string;
  handoff_offer?: { actor: string; version: number; revision: number };
  source?: string;
  result?: string;
  evidence?: string;
  feedback?: string;
  reuse?: boolean;
  replacement?: { title: string; depends_on?: string[]; goal_version?: number; requirements?: TaskRequirements; worker?: string; acceptance: string; writes: string[]; constraints?: string[] };
  supersedes?: { id: string; version: number; revision: number };
  superseded_by?: string;
  message_source?: { seq: number };
  dismissed_worker_name?: string;
  change_request?: { actor: string; revision: number; version: number };
  stop_receipt?: { actor: string; revision: number; evidence: string };
  writes: string[];
  /** Dispute this task competes in as a proposal. */
  dispute?: string;
  request_id?: string;
  usage?: {
    input_tokens: number | null;
    cached_input_tokens?: number | null;
    output_tokens: number | null;
  };
}
function TaskChange({ previous, name }: { previous?: Task; name: (id: string) => string }) {
  if (!previous) return <p>Earlier task unavailable</p>;
  const change = previous.change_request;
  const receipt = previous.stop_receipt;
  return (
    <>
      {change && <p>Changed by {name(change.actor)} · Board revision {change.revision}</p>}
      <p>Previous goal · {previous.title}</p>
      <p>Previous check · {previous.acceptance}</p>
      {previous.constraints?.map((rule,i) => <p key={rule}>Previous constraint {i+1} · {rule}</p>)}
      <p>Previous writes · {previous.writes.join(", ") || "Read only"}</p>
      {receipt && <p>Stop confirmed by {name(receipt.actor)} · Board revision {receipt.revision} · {receipt.evidence}</p>}
    </>
  );
}

interface Board {
  plans?: ConfirmedPlan[];
  director: string;
  objective: string;
  goals?: Goal[];
  goal_version?: number;
  departments: Team[];
  jobs: Task[];
  disputes?: Dispute[];
}
interface View extends WorkSeats {
  follow_ups?: Record<string, FollowUp[]>;
  unanswered_follow_ups?: Record<string, FollowUp[]>;
  approvals?: Record<string, Delivery>;
  revision: number;
  receipt?: { id?: string; seq: number; reused: boolean; next_claim?: { id: string; version: number } };
  board: Board | null;
}
type Form = {
  fromTopology?: AssignmentIntent;
  seatIntent?: SeatIntent;
  followUpID?: string;
  op: string;
  goal?: Goal;
  goalVersion?: number;
  team?: Team;
  job?: Task;
  member?: string;
  /** A spike of a split verdict: `create` without a team, prefilled and keyed by its request ID. */
  spike?: NonNullable<SpikeTask["draft"]>;
};
const labels: Record<string, string> = {
  follow_up: "Send follow-up",
  intake: "Register my task",
  rename_department: "Rename department",
  remove_department: "Remove department",
  claim: "Claim task",
  start: "Start work",
  submit: "Submit for review",
  vote: "Record peer review",
  withdraw: "Withdraw vote",
  accept: "Accept delivery",
  return: "Return for changes",
  director: "Replace director",
  lead: "Replace lead",
  open: "Open project",
  revise_goal: "Change goal",
  department: "Create department",
  capacity: "Change capacity",
  request_capacity: "Request seats",
  review_capacity: "Review seat request",
  approve_capacity: "Approve seats",
  decline_capacity: "Decline request",
  withdraw_capacity: "Withdraw request",
  staff: "Add employee",
  release: "Release employee",
  create: "Add task",
  revise: "Change task",
  assign: "Assign employee",
  handoff: "Hand off to department",
  offer_handoff: "Open for team claims",
  stopped: "Confirm work stopped",
  cancel: "Cancel task",
};
const states: Record<string, string> = {
  queued: "Awaiting assignment",
  assigned: "Awaiting start",
  working: "In progress",
  stopping: "Stop requested",
  review: "Awaiting review",
  accepted: "Accepted",
  cancelled: "Cancelled",
};
const isLive = (job: Task) => job.state !== "accepted" && job.state !== "cancelled";
const executing = (job: Task) => ["assigned", "working", "stopping"].includes(job.state);

export function CompanyDesk({
  rooms,
  openChat,
  openChecklist,
  room,
  refresh,
  focus: target,
  focusBlocker,
  change,
  clearChange,
  returnToTopology,
  refreshRoster,
  members,
  onInvite,
  owner,
  self,
}: {
  owner: boolean;
  self?: Access;
  room: Room;
  rooms: Room[];
  openChat: (slug: string, seq?: number) => void;
  openChecklist: (slug: string, id: string) => void;
  refresh: number;
  focus?: string | BlockerTarget;
  focusBlocker: (target?: BlockerTarget) => void;
  change?: TopologyIntent;
  clearChange: () => void;
  returnToTopology: (id: string, receipt?: string) => void;
  refreshRoster: () => void;
  members: Member[];
  onInvite: () => void;
}) {
  const [view, setView] = useState<View | null>(null);
  const [delivery, setDelivery] = useState<Delivery>();
  const [show, setShow] = useState(true);
  const [draft, setDraft] = useState<Form | null>(null);
  const [planning, setPlanning] = useState(false);
  const [planFocus, focusPlanTask] = useState<string>();
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [parent, setParent] = useState("");
  const [worker, setWorker] = useState("");
  const [placementLost, setPlacementLost] = useState(false);
  const [addToTeam, setAddToTeam] = useState(false);
  const [compared, setCompared] = useState<{key:string;ids:string[]}>();
  const [inputs, setInputs] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [retry, setRetry] = useState(0);
  const dialog = useRef<HTMLDialogElement>(null);
  const path = "/api/v1/rooms/" + encodeURIComponent(room.slug) + "/company";
  const rosterKey = members
    .map((m) => m.member_id)
    .sort()
    .join(",");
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
  }, [path, refresh, retry, rosterKey]);
  useEffect(() => {
    if (draft && !dialog.current?.open) {
      dialog.current?.showModal();
      if (draft.op === "follow_up") dialog.current?.querySelector<HTMLTextAreaElement>("textarea[name=note]")?.focus();
    }
    if (!draft) dialog.current?.close();
  }, [draft]);
  const board = view?.board;
  const blocker = typeof target === "object" ? target : undefined;
  const focus = planFocus ?? (typeof target === "string" ? target :
    blocker && board && currentBlocker(room.slug, blocker, board.jobs) ? blocker.id : undefined);
  useEffect(()=>focusPlanTask(undefined),[target,room.slug]);
  useEffect(() => {
    if (blocker && view && !focus) {
      setNotice("The linked task changed or is unavailable. Check Upcoming work again.");
      focusBlocker(undefined);
    }
  }, [blocker,view,focus,focusBlocker]);
  const employees = members.filter((m) => !m.is_human && !m.removed);
  const labelsBySeat = staffLabels(employees.map(m => [m.member_id,m.display_name] as const));
  const name = (id: string) =>
    id === "human_" + room.slug
      ? "Project owner"
      : (labelsBySeat.get(id) ?? "Unavailable");
  const goals: Goal[] = board?.goals ?? (board ? [{
    version: board.goal_version ?? 1,
    revision: 1, objective: board.objective, constraints: [], criteria: [], decisions: [],
  }] : []);
  const teams = board?.departments ?? [];
  const jobs = board?.jobs ?? [];
  const reserved = new Set([board?.director, ...teams.flatMap((d) => [d.lead, ...d.staff])]);
  const revoked = employees.filter(m => m.status_reason === "access_revoked" && reserved.has(m.member_id));
  const releasingRevoked = draft?.op === "release" && revoked.some(m => m.member_id === draft.member);
  const free = employees.filter(
    (m) =>
      !reserved.has(m.member_id) && !m.muted && m.status !== "offline" && !isChatWorker(m.client_type),
  );
  const actor = owner ? "human_" + room.slug : self?.seats[room.slug];
  const readonly = room.archived || (!owner && (!actor || !self?.writable[room.slug]));
  const access = workAccess(self);
  const director = owner || board?.director === actor;
  const myTeams = teams.filter((t) => owner || t.lead === actor);
  const inspect = !room.archived && show && jobs.some(isLive) && (owner || self?.role === "lead");
  const scope = inspect ? JSON.stringify([room.server_id, room.slug, self?.id, self?.role, actor]) : "";
  const needsUpdate = new Set(jobs.filter(isLive).flatMap(j => [j.worker, j.reviewer]));
  const presence = members.filter(m => needsUpdate.has(m.member_id))
    .map(m => [m.member_id, m.status, m.muted, m.auto_wake, m.listener_active, m.last_delivered_seq, m.last_read_seq]).sort();
  const list = useTaskList<ListedJob>(room.server_id, scope,
    JSON.stringify([view?.revision, retry, room.paused, room.max_auto_turns, room.auto_turns_used, room.open_question_count, presence]), true);
  const waitingForTasks = inspect && !list;
  const scrollPanel = useRef<HTMLDivElement>(null);
  const pendingJump = useRef<ReturnType<typeof trackWorkJump> | null>(null);
  useLayoutEffect(() => () => pendingJump.current?.cancel(), [view?.revision]);
  useLayoutEffect(() => {
    const panel = scrollPanel.current;
    if (!focus || !board || !show || !panel) return;
    const node = panel.querySelector<HTMLElement>("[data-focused=true]");
    if (!node) return;
    if (node instanceof HTMLDetailsElement) {
      node.open = true;
      const group = node.parentElement?.closest("details");
      if (group) group.open = true;
      if (blocker) node.querySelector<HTMLElement>(":scope > summary")?.focus({preventScroll:true});
    } else if (blocker) {
      node.focus({preventScroll:true});
    }
    if (planFocus && !blocker) node.focus({preventScroll:true});
    node.scrollIntoView({ block: planFocus || blocker || node.matches(".dept") ? "start" : "nearest" });
    const plans = !!panel.querySelector("[data-upcoming-loading]");
    if (!plans && !waitingForTasks) return;
    const jump = trackWorkJump(panel,node,{plans, tasks:waitingForTasks});
    pendingJump.current = jump;
    return () => {
      jump.cancel();
      pendingJump.current = null;
    };
  }, [focus, !!board, show, blocker, planFocus]);
  useLayoutEffect(() => {
    if (!waitingForTasks) pendingJump.current?.settle("tasks");
  }, [waitingForTasks]);
  const listed = new Map(list?.tasks?.filter(t => t.room === room.slug).map(t => [t.id, t]));
  const locked =
    !owner && (room.paused || (room.max_auto_turns > 0 && room.auto_turns_used >= room.max_auto_turns));
  const canOpen = !readonly && access.plan;
  const selectedTeam = teams.find((t) => t.id === draft?.team?.id);
  const isBusy = (id: string) =>
    jobs.some(
      (j) => executing(j) && (j.worker === id || j.replacement?.worker === id) && j.id !== draft?.job?.id,
    );
  const unavailableReason = (id: string) => {
    const member = employees.find((m) => m.member_id === id);
    if (!member) return "Removed";
    if (member.status_reason === "access_revoked") return "Access revoked";
    if (isChatWorker(member.client_type)) return "Chat only";
    return member?.muted ? "Muted" : "Offline";
  };
  const up = (id: string) =>
    employees.some(
      (m) => m.member_id === id && m.status !== "offline" && !m.muted && !isChatWorker(m.client_type),
    );
  const begin = (f: Form) => {
    if (readonly || (locked && f.op !== "stopped")) return;
    if (blocker) focusBlocker(undefined);
    setParent(director ? "" : (myTeams[0]?.id ?? ""));
    const previous = f.op === "revise" && access.dispatch && f.job?.worker;
    setWorker(previous && up(previous) && executable(previous) ? previous : "");
    setPlacementLost(false);
    setAddToTeam(false);
    setCompared(undefined);
    setInputs(f.op === "revise" ? f.job?.depends_on ?? [] : []);
    setNotice("");
    setDraft({ ...f, goal: goals.at(-1), goalVersion: board?.goal_version ?? 1,
      followUpID: f.op === "follow_up" ? crypto.randomUUID() : undefined });
    setError("");
  };
  const followHeld = room.paused || (room.max_auto_turns > 0 && room.auto_turns_used >= room.max_auto_turns);
  const canAsk = (job: Task, team: Team) => {
    if (readonly || job.dispute || !job.worker || !["assigned", "working"].includes(job.state)) return false;
    const supervisor = job.worker === team.lead
      ? (team.parent ? teams.find(t => t.id === team.parent)?.lead : board?.director)
      : team.lead;
    return owner || (access.dispatch && !!actor && up(actor) && actor !== job.worker && actor === supervisor);
  };
  const mayAssign = (team: Team) => !readonly && !followHeld && access.dispatch &&
    (owner || (!!actor && up(actor) && actor === team.lead));
  const currentSeatAction = (intent: SeatIntent, team?: Team) => {
    if (!team || readonly || followHeld || !access.dispatch || (!owner && (!actor || !up(actor)))) return false;
    const supervisor = team.parent ? teams.find(t => t.id === team.parent)?.lead : board?.director;
    if (!matchesSeats(intent,room.server_id,room.slug,supervisor,team,view?.revision)) return false;
    if (intent.operation === "release") return (owner || actor === team.lead) &&
      employees.some(m => m.member_id === intent.member) &&
      !jobs.some(j => isLive(j) && (j.worker === intent.member || j.replacement?.worker === intent.member));
    if (intent.operation === "staff") return owner || actor === team.lead;
    if (intent.operation === "request_capacity" || intent.operation === "withdraw_capacity")
      return !owner && actor === team.lead && actor !== supervisor;
    return owner || (actor === supervisor && (intent.operation === "capacity" || actor !== team.lead));
  };
  const consumed = useRef<TopologyIntent | undefined>(undefined);
  useEffect(() => {
    if (!change || !view || consumed.current === change) return;
    consumed.current = change;
    clearChange();
    if (busy || draft) return;
    if (change.departmentTarget) {
      const team = teams.find(d => d.id === change.id);
      if (!team || focus !== change.id || !currentSeatAction(change,team)) {
        setNotice("This department or seat request changed. Check the current team in Work.");
        return;
      }
      begin({op:change.operation,team,seatIntent:change,member:change.member});
      return;
    }
    const job = jobs.find(j => j.id === change.id);
    const team = teams.find(d => d.id === change.department);
    const allowed = job && team && (
      (change.op === "assign" && mayAssign(team)) ||
      (change.op === "follow_up" && canAsk(job,team) && !followHeld && up(job.worker)) ||
      (change.op === "revise" && owner && teamAccess(access,owner,false).revise && proposalTaskActions(board?.disputes,job).revise)
    );
    if (readonly || locked || !job || !team || !allowed || focus !== change.id ||
        !matchesAssignment(change,room.server_id,room.slug,job,board?.goal_version ?? 1)) {
      setNotice("This assignment changed or is unavailable. Check the current task in Work.");
      return;
    }
    begin({op:change.op,team,job,fromTopology:change});
  }, [change,view,owner,readonly,locked,focus,room.server_id,room.slug,busy,draft]);
  const exit = (saved?: View, receipt?: string) => {
    if (draft?.seatIntent) returnToTopology(draft.seatIntent.id,receipt);
    if (draft?.fromTopology && draft.job) {
      const updated = saved?.board?.jobs.find(j => j.id === draft.job?.id);
      returnToTopology(updated?.superseded_by ?? draft.job.id,receipt);
    }
    setDraft(null);
    setError("");
  };
  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (!draft || busy || followError || staleGoal || staleReturn || staleCancel || staleRevision || staleAssignment || staleSeats || invalidPlacement || invalidWorker ||
        op === "review_capacity" ||
        (op === "assign" && !worker)) return;
    const form = new FormData(e.currentTarget);
    const goal = form.has("goal-criteria") ? takeGoal(form, draft.op === "open" ? 0 : draft.goalVersion ?? 1) : undefined;
    const requirements = needsScope ? readRequirements(form) : undefined;
    const data = Object.fromEntries(form);
    const action: Record<string, unknown> = { op: draft.op, ...data };
    if (draft.fromTopology?.op === "assign") {
      const {server,room,goal,currentGoal} = draft.fromTopology;
      action.topology = {server,room,task_goal:goal,channel_goal:currentGoal};
    } else if (draft.seatIntent) {
      const {server,room,lead,supervisor} = draft.seatIntent;
      action.topology = {server,room,lead,supervisor};
      if (draft.seatIntent.operation === "release") {
        const {capacity,parent,member,revision} = draft.seatIntent;
        if (!member || member !== draft.member) return;
        action.version = revision;
        action.topology = {server,room,lead,supervisor,capacity,parent,member};
      } else if (draft.seatIntent.operation === "staff") {
        if (data.member !== worker) return;
        action.version = draft.seatIntent.revision;
        action.topology = {server,room,lead,supervisor,capacity:draft.seatIntent.capacity};
      }
    }
    if (op === "assign" && addToTeam) {
      if (!canAddAndAssign || data.worker !== worker) return;
      action.op = "staff_assign";
      action.capacity_revision = draft.team?.capacity_revision ?? 0;
      action.goal_version = draft.goalVersion;
    }
    if (requirements) action.requirements = requirements;
    if (op === "create" || op === "revise") action.depends_on = inputs;
    if (pendingInputs && inputs.length) action.worker = "";
    if (goal) action.goal = goal;
    else if (needsScope) action.goal_version = draft.goalVersion;
    if (form.has("reviewMode")) {
      action.review_policy = readPolicy(form);
      for (const key of [
        "reviewMode",
        "requiredPeers",
        "passPercent",
        "reviewMembers",
        "requireOwnerNote",
        "requireOwnerEvidence",
      ])
        delete action[key];
    }
    if (op === "vote" || op === "withdraw") {
      action.op = "vote";
      action.vote_revision = draft.job?.review_votes?.find((v) => v.member === actor)?.revision;
      if (op === "withdraw") action.decision = "withdraw";
    }
    if (op === "accept" || op === "return") action.review_revision = draft.job?.review_revision;
    if (draft.team && draft.op !== "handoff") action.department = draft.team.id;
    if (op === "follow_up" && draft.job) {
      action.worker = draft.job.worker;
      action.goal_version = draft.job.goal_version ?? 1;
      action.request_id = draft.followUpID;
    }
    if (op === "release" && draft.member) action.member = draft.member;
    if (op === "director" || op === "lead") action.previous = draft.member ?? draft.team?.lead;
    if (draft.job) {
      action.id = draft.job.id;
      action.version = draft.job.version;
    }
    if (data.capacity) action.capacity = Number(data.capacity);
    if (form.has("failed_constraint")) {
      if (data.failed_constraint === "") delete action.failed_constraint;
      else action.failed_constraint = Number(data.failed_constraint);
    }
    if (op === "request_capacity" || op === "capacity")
      action.version = draft.team?.capacity_revision ?? 0;
    if (op === "approve_capacity" || op === "decline_capacity" || op === "withdraw_capacity")
      action.version = draft.team?.capacity_request?.revision;
    if (typeof data.constraints === "string")
      action.constraints = data.constraints.split("\n").map((line) => line.trim()).filter(Boolean);
    if (typeof data.writes === "string")
      action.writes = data.writes
        .split("\n")
        .map((p) => p.trim())
        .filter(Boolean);
    setBusy(true);
    try {
      const v = await request<View>(path, {
        method: "POST",
        headers: owner ? { "X-Hakengaisya-Owner": "board" } : { "X-Hakengaisya-Member": "board" },
        body: JSON.stringify(action),
      });
      update(v);
      setRetry((n) => n + 1);
      const receipt = op === "follow_up" && v.receipt
        ? `${v.receipt.reused ? "Already posted" : "Posted"} · Follow-up #${v.receipt.seq} for ${v.receipt.id}` : undefined;
      if (receipt) setNotice(receipt);
      else if (v.receipt?.reused)
        setNotice("Already registered · " + (v.receipt.id ?? "Work") + " · See #" + v.receipt.seq);
      else if (v.receipt?.next_claim)
        setNotice((op === "submit" ? "Submitted for review. " : op === "stopped" ? "Work stopped. " : "") +
          "Check " + v.receipt.next_claim.id + " for the next available task.");
      let confirmation = receipt;
      if (op === "assign" && v.receipt?.id) {
        confirmation = addToTeam
          ? `Added ${name(worker)} to ${draft.team?.name} and assigned ${v.receipt.id} · Waiting for start`
          : `Assigned ${v.receipt.id} to ${name(worker)} · Waiting for start`;
        if (!draft.fromTopology) setNotice(confirmation);
      }
      if (draft.seatIntent && v.receipt)
        confirmation = op === "release" && draft.member ? `Returned ${name(draft.member)} to the channel pool` :
          op === "staff" ? `Added ${name(worker)} to ${draft.team?.name}` :
          `${draft.team?.name} · ${labels[draft.op]} · Saved #${v.receipt.seq}`;
      if (releasingRevoked) confirmation = "Released the previous employee’s Work position.";
      exit(v,confirmation);
      setShow(true);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Unable to save. Check the room and try again.");
      setRetry((n) => n + 1);
    } finally {
      setBusy(false);
    }
  };
  // Dispute actions are owner-only; the desk keeps its own dialog and errors.
  const sendDispute = async (action: Record<string, unknown>) => {
    try {
      const v = await request<View>(path, {
        method: "POST",
        headers: { "X-Hakengaisya-Owner": "board" },
        body: JSON.stringify(action),
      });
      update(v);
      return v.receipt;
    } finally {
      setRetry((n) => n + 1);
    }
  };
  const op = draft?.op;
  const unanswered = draft?.job ? view?.unanswered_follow_ups?.[draft.job.id]?.length ?? 0 : 0;
  const followTarget = employees.find(m => m.member_id === draft?.job?.worker);
  const currentJob = jobs.find(j => j.id === draft?.job?.id);
  const reviewHold = (id: string) => {
    const ref = op === "assign" ? reviewReservation(currentJob,jobs,id) : undefined;
    return ref && reviewWaitLabel(ref);
  };
  const staleSeats = !!draft?.seatIntent && !currentSeatAction(draft.seatIntent,selectedTeam);
  const staleAssignment = op === "assign" && !!draft?.fromTopology && (!selectedTeam || !mayAssign(selectedTeam) ||
    !matchesAssignment(draft.fromTopology,room.server_id,room.slug,currentJob,board?.goal_version ?? 1));
  const staleGoal = op === "revise_goal" && (!owner || !board || (board.goal_version ?? 1) !== draft?.goalVersion);
  const staleCancel = op === "cancel" && (!currentJob || !selectedTeam || currentJob.version !== draft?.job?.version ||
    currentJob.state !== draft.job.state || currentJob.department !== selectedTeam.id ||
    !teamAccess(access,owner || selectedTeam.lead === actor,false).revise || !proposalTaskActions(board?.disputes,currentJob).cancel);
  const staleRevision = op === "revise" && (!currentJob || !selectedTeam || currentJob.version !== draft?.job?.version ||
    currentJob.worker !== draft.job.worker || currentJob.state !== draft.job.state || currentJob.department !== selectedTeam.id ||
    (board?.goal_version ?? 1) !== draft.goalVersion || !teamAccess(access,owner || selectedTeam.lead === actor,false).revise ||
    !proposalTaskActions(board?.disputes,currentJob).revise);
  const followError = op !== "follow_up" ? "" :
    !currentJob || !selectedTeam || !canAsk(currentJob, selectedTeam) ||
    currentJob.version !== draft?.job?.version || currentJob.worker !== draft.job.worker ||
    currentJob.department !== selectedTeam.id || currentJob.state !== draft.job.state ||
    (currentJob.goal_version ?? 1) !== (draft.job.goal_version ?? 1)
      ? "This assignment changed. Reopen the task before sending."
      : followUpBlocker(followTarget, followHeld);
  const goalImpact = owner && view && draft?.goal && !staleGoal && !staleRevision &&
    (op === "revise" || op === "revise_goal") ?
    <GoalImpact key={JSON.stringify([room.slug,view.revision,draft.goal.version,refresh,retry])}
      room={room.slug} revision={view.revision} version={draft.goal.version}
      team={id=>teams.find(t=>t.id === id)?.name ?? "Former team"}/> : undefined;
  const affected = draft?.job && (op === "revise" || op === "cancel")
    ? changeImpact(jobs, draft.job.id) : [];
  const requiredReview = reviewRequirements(owner, op, draft?.job?.review_policy);
  const myVote = (job?: Task) => job?.review_votes?.find((v) => v.member === actor);
  const peerSignoff = (j: Task) =>
    j.review_policy?.mode === "cross_review" && (board?.director === j.worker || j.reviewer === "peer_review");
  const canReview = (id: string) => up(id) && (view?.review_seats?.includes(id) ?? true);
  const staleReturn = op === "return" && (!currentJob || !selectedTeam || currentJob.state !== "review" ||
    currentJob.version !== draft?.job?.version || currentJob.review_revision !== draft.job.review_revision ||
    currentJob.department !== selectedTeam.id || currentJob.worker !== draft.job.worker ||
    peerSignoff(currentJob) || !actor || actor === currentJob.worker || actor !== (currentJob.reviewer ?? selectedTeam.lead) ||
    (!owner && !canReview(actor)));
  const reviewerKey = (id: string) => {
    const seat = employees.find((m) => m.member_id === id);
    return JSON.stringify([seat?.client_type.trim().toLowerCase(), seat?.conversation_ref?.trim().toLowerCase() || id]);
  };
  const peerAccess = (j: Task, id: string) => {
    const seat = employees.find(m => m.member_id === id);
    if (!seat || seat.muted || isChatWorker(seat.client_type) || id === j.worker ||
        (view?.review_seats && !view.review_seats.includes(id)) || competingReviewer(j, id, jobs, teams)) return false;
    if (reviewerKey(id) === reviewerKey(j.worker)) return false;
    const named = j.review_policy?.reviewers;
    return named ? named.includes(id) : peerSignoff(j) ? !!view?.lead_seats?.includes(id) : reserved.has(id);
  };
  const ballot = (j: Task) => {
    if (!peerSignoff(j) || j.state !== "review") return j;
    const votes = j.review_votes?.filter(v => peerAccess(j, v.member));
    if (votes?.length === j.review_votes?.length) return j;
    return { ...j, review_outcome: "pending" as const, review_votes: votes };
  };
  const eligiblePeer = (j: Task, id: string) => {
    if (!up(id) || !peerAccess(j, id)) return false;
    return !ballot(j).review_votes?.some(v => v.member !== id && reviewerKey(v.member) === reviewerKey(id));
  };
  const missingPeers = (j: Task) => {
    if (j.state !== "review" || !peerSignoff(j)) return 0;
    const available = new Set(ballot(j).review_votes?.map(v => reviewerKey(v.member)));
    for (const m of employees) if (eligiblePeer(j, m.member_id)) available.add(reviewerKey(m.member_id));
    return Math.max(0, (j.review_policy?.required_count ?? 1) - available.size);
  };
  const mayVote = (j: Task) => {
    const p = j.review_policy;
    return !!(
      !owner &&
      !readonly &&
      actor &&
      !locked &&
      j.state === "review" &&
      p?.mode === "cross_review" &&
      eligiblePeer(j, actor) &&
      (myVote(j) || (ballot(j).review_votes?.length ?? 0) < p.required_count)
    );
  };
  const needsWorker = op === "assign" || op === "create" || op === "revise";
  const needsScope = op === "intake" || op === "create" || op === "revise" || op === "handoff";
  const canManageSelected = access.dispatch && (owner || selectedTeam?.lead === actor);
  const executable = (id: string) => !!view && canExecute(view, id);
  const downstream = new Set(affected.map(({ job }) => job.id));
  const inputChoices = selectedTeam && (op === "revise" || op === "create")
    ? jobs.filter(j => j.department === selectedTeam.id && j.id !== draft?.job?.id && !j.dispute &&
      !downstream.has(j.id) && ((j.state !== "cancelled" && j.state !== "stopping") || inputs.includes(j.id))) : [];
  const pendingInputs = inputs.some(id => !inputChoices.some(j => j.id === id && j.state === "accepted" && j.result));
  const canAddAndAssign = op === "assign" && selectedTeam && draft?.team && currentJob &&
    mayAssign(selectedTeam) && currentJob.department === selectedTeam.id && !currentJob.dispute &&
    currentJob.state === "queued" && !currentJob.worker && currentJob.version === draft.job?.version &&
    !currentJob.blocked_by && !currentJob.waiting_for?.length && !currentJob.duplicate_of &&
    draft.goalVersion === (board?.goal_version ?? 1) && draft.goalVersion === (currentJob.goal_version ?? 1) &&
    draft.team.lead === selectedTeam.lead && (draft.team.capacity_revision ?? 0) === (selectedTeam.capacity_revision ?? 0) &&
    selectedTeam.staff.length < selectedTeam.capacity;
  const comparisonKey = op === "assign" ? JSON.stringify([room.server_id, room.slug, currentJob?.id,
    currentJob?.version,view?.revision,!!canAddAndAssign,retry,actor,members.map(m=>[
      m.member_id, m.status === "offline", m.removed, m.muted, m.client_type, executable(m.member_id),
    ]).sort()]) : "";
  const confirmed = compared?.key === comparisonKey ? new Set(compared.ids) : undefined;
  const pool = canAddAndAssign ? free.filter(m => executable(m.member_id) &&
    (!confirmed || confirmed.has(m.member_id)) &&
    !isBusy(m.member_id) && !reviewHold(m.member_id) && !currentJob?.review_policy?.reviewers?.includes(m.member_id)) : [];
  // A disabled selected option would be omitted from FormData, silently queuing a different brief.
  const invalidWorker = needsWorker && !pendingInputs && !!worker &&
    (!canManageSelected || !executable(worker) || !up(worker) || isBusy(worker) || !!reviewHold(worker) ||
      (op === "assign" && currentJob?.review_policy?.reviewers?.includes(worker)) ||
      (op === "assign" && addToTeam ? !pool.some(m => m.member_id === worker)
        : selectedTeam?.lead !== worker && !selectedTeam?.staff.includes(worker)));
  const canChooseDirector =
    board &&
    view && up(board.director) && canLead(view, board.director) &&
    ((op === "department" && !parent) ||
      (op === "lead" && !selectedTeam?.parent && board.director !== selectedTeam?.lead));
  const placing = draft?.seatIntent?.operation === "staff";
  const managerChoices = free.filter(m => placing ? executable(m.member_id)
    : op === "staff" || (!!view && canLead(view, m.member_id)));
  const invalidPlacement = placing && !managerChoices.some(m => m.member_id === worker);
  useEffect(() => {
    if (invalidPlacement && worker) {
      setWorker("");
      setPlacementLost(true);
    }
  },[invalidPlacement,worker]);
  function teamSection(d: Team, depth = 0): React.ReactNode {
    const rights = teamAccess(access,
      !readonly && (owner || d.lead === actor),
      !readonly && (owner || actor === (d.parent ? teams.find((t) => t.id === d.parent)?.lead : board?.director)),
    );
    const manage = rights.dispatch;
    const supervise = rights.capacity;
    const work = jobs.filter((j) => j.department === d.id);
    const waiting = work.filter((j) => j.state === "queued");
    const blocked = waiting.filter((j) => j.blocked_by || j.duplicate_of || j.waiting_for?.length || (j.from && !j.handoff_offer));
    const openCount = waiting.length - blocked.length;
    const activeCount = work.filter(executing).length;
    const reviewCount = work.filter(j => j.state === "review").length;
    const freeSeats = d.capacity - d.staff.length;
    const pending = d.capacity_request;
    const decision = d.capacity_decision;
    return (
      <section className="dept" key={d.id} data-focused={focus === d.id}>
        <header className="company-row">
          {depth > 0 && <CornerDownRight size={14} />}
          <div className="company-title">
            <strong>{d.name}</strong>
            <button
              className="company-lead"
              disabled={!owner || readonly}
              title={owner ? "Replace lead" : undefined}
              onClick={() => begin({ op: "lead", team: d })}
            >
              Lead · {name(d.lead)}
              {d.lead === "human_"+room.slug ? " · temporary" : up(d.lead) ? "" : " (offline)"}
            </button>
          </div>
          <button
            className="btn"
            disabled={!supervise || locked || !!pending}
            title={pending ? "Seat request pending" : supervise ? "Change employee capacity" : "Employee seats"}
            onClick={() => begin({ op: "capacity", team: d })}
          >
            <Users size={14} />
            {d.staff.length} / {d.capacity}
          </button>
          {rights.plan && !locked && (
            <button className="btn" onClick={() => begin({ op: "rename_department", team: d })}>
              Rename
            </button>
          )}
          {rights.remove &&
            !locked &&
            !work.length &&
            !pending &&
            !d.staff.length &&
            !teams.some((t) => t.parent === d.id) && (
              <button className="btn" onClick={() => begin({ op: "remove_department", team: d })}>
                Remove
              </button>
            )}
          {manage && !supervise && !locked && !pending && d.capacity < 1000 && (
            <button className="btn" onClick={() => begin({ op: "request_capacity", team: d })}>
              <Users size={14} />
              Request seats
            </button>
          )}
          {manage && !locked && (
            <button
              className="btn"
              disabled={d.staff.length >= d.capacity}
              onClick={() => begin({ op: "staff", team: d })}
            >
              <UserPlus size={14} />
              Staff
            </button>
          )}
          {rights.plan && !locked && (
            <button className="btn btn-primary" onClick={() => begin({ op: "create", team: d })}>
              <Plus size={14} />
              Task
            </button>
          )}
        </header>
        {(manage || supervise) && (
          <div className="company-load company-note">
            <span>{activeCount} active</span>
            {reviewCount > 0 && <span>{reviewCount} in review</span>}
            <span>{openCount} open {openCount === 1 ? "task" : "tasks"}</span>
            {!!blocked.length && <span>{blocked.length} on hold</span>}
            <span>{freeSeats} free {freeSeats === 1 ? "seat" : "seats"}</span>
          </div>
        )}
        {(manage || supervise) && pending && (
          <div className="company-seats company-row">
            <div className="company-title">
              <strong>{pending.current} → {pending.requested} seats requested</strong>
              <small>{name(pending.requested_by)} · Waiting for {name(pending.supervisor)} or the owner</small>
              <p>{pending.reason}</p>
            </div>
            {supervise && !locked && (
              <div className="company-row">
                <button className="btn" onClick={() => begin({ op: "decline_capacity", team: d })}>Decline</button>
                <button className="btn btn-primary" onClick={() => begin({ op: "approve_capacity", team: d })}>Approve</button>
              </div>
            )}
            {actor === pending.requested_by && !locked && (
              <button className="btn" onClick={() => begin({ op: "withdraw_capacity", team: d })}>Withdraw</button>
            )}
          </div>
        )}
        {(manage || supervise) && !pending && decision && (
          <details className="company-note company-seat-result">
            <summary>Seat request {decision.decision} · {decision.current} → {decision.requested} requested</summary>
            <p>{name(decision.requested_by)} · {decision.reason}</p>
            <p>{name(decision.by)} · {decision.note ?? decision.decision}</p>
          </details>
        )}
        {d.staff.length > 0 && (
          <div className="company-people">
            {d.staff.map((id) => {
              const active = jobs.find((j) => executing(j) && (j.worker === id || j.replacement?.worker === id));
              const reviews = jobs.filter(j => j.state === "review" && j.worker === id).length;
              const retained = !!active || reviews > 0;
              const detail = active?.worker === id ? active.id : active ? "Reserved" : "";
              const availability = [!up(id) && unavailableReason(id), detail || (up(id) && (executable(id) ? "Available" : "No execution access")),
                reviews > 0 && reviews + " in review"].filter(Boolean).join(" · ");
              return (
                <button
                  className="company-person"
                  disabled={!manage || locked || retained}
                  title={active ? "Finish or transfer this assignment before release" :
                    reviews ? "Wait for review before removing this employee" : manage ? "Release from department" : undefined}
                  key={id}
                  onClick={() => begin({ op: "release", team: d, member: id })}
                >
                  <span className={"company-dot " + (up(id) ? (active ? "active" : executable(id) ? "available" : "") : "")} />
                  {name(id)}
                  <small>{availability}</small>
                  {manage && !locked && !retained && <X size={12} />}
                </button>
              );
            })}
          </div>
        )}
        {work.length === 0 && <p className="company-note">No tasks assigned to this department.</p>}
        {work
          .filter((j) => j.state !== "cancelled")
          .map((j) => (
            <div className="company-job" key={j.id} data-focused={j.id === focus}
              tabIndex={(blocker || planFocus) && j.id === focus ? -1 : undefined}
              role={blocker && j.id === focus ? "group" : undefined}
              aria-label={blocker && j.id === focus ? j.id + " · " + j.title : undefined}>
              <div className="company-row">
                <span className="mono company-id">{j.id} · Goal v{j.goal_version ?? 1}</span>
                <strong>{j.title}</strong>
                <span className={"company-status " + j.state}>
                  {j.state === "queued" && j.from
                    ? (j.handoff_offer ? "Open for claims" : "Awaiting lead")
                    : states[j.state]}
                </span>
              </div>
              <dl className="delivery-facts">
                <div>
                  <dt>Assigned to</dt>
                  <dd>
                    {j.worker ? j.dismissed_worker_name || name(j.worker) : "Unassigned"}
                    {j.dismissed_worker_name && j.state==="stopping" ? " · Dismissed · Files locked until verified stop" : j.reuse ? " · Same conversation assigned" : ""}
                  </dd>
                </div>
                <div>
                  <dt>Acceptance</dt>
                  <dd>{j.acceptance}</dd>
                </div>
                {j.requirements && (
                  <div>
                    <dt>Work type</dt>
                    <dd>{requirementsLabel(j.requirements)}</dd>
                  </div>
                )}
                {!!j.constraints?.length && (
                  <div>
                    <dt>Constraints</dt>
                    <dd><ol className="task-constraints">
                      {j.constraints.map(rule => <li key={rule}>{rule}</li>)}
                    </ol></dd>
                  </div>
                )}
                {j.result && (
                  <div>
                    <dt>Deliverable</dt>
                    <dd>
                      <code>{j.result}</code>
                    </dd>
                  </div>
                )}
                {j.evidence && (
                  <div>
                    <dt>Evidence</dt>
                    <dd>{j.evidence}</dd>
                  </div>
                )}
              </dl>
              <TaskWait wait={currentWait(room.slug, j, listed.get(j.id), labelsBySeat)}
                open={seq => openChat(room.slug, seq)} />
              {j.duplicate_of && <p className="company-note">Duplicate of {j.duplicate_of}. Use the original task or revise this one.</p>}
              {j.blocked_by && <p className="company-note">Waiting on {j.blocked_by} to release its write scope.</p>}
              {!!j.depends_on?.length && (
                <div className="company-inputs">
                  <small>Required deliveries</small>
                  {j.depends_on.map(id => {
                    const input = jobs.find(item => item.id === id);
                    const retired = !input || input.state === "cancelled" || input.state === "stopping";
                    const replacement = retired ? latestReplacement(jobs, id) : undefined;
                    return (
                      <p key={id}>
                        <span className="mono">{id}</span> · {input?.title ?? "Unavailable"} · {" "}
                        {retired ? "Revise this task to replace the input" : input.state === "accepted" ? "Accepted" : "Waiting for acceptance"}
                        {replacement && " · Replacement " + replacement.id}
                        {retired && rights.revise && !locked && j.state === "queued" && (
                          <button type="button" className="task-source-link" onClick={() => {
                            begin({ op: "revise", team: d, job: j });
                            if (replacement)
                              setInputs([...new Set((j.depends_on ?? []).map(prev => prev === id ? replacement.id : prev))]);
                          }}>
                            {replacement ? "Review switch to " + replacement.id : "Review inputs"}
                          </button>
                        )}
                      </p>
                    );
                  })}
                </div>
              )}
              <TaskFollowUps items={view?.follow_ups?.[j.id]} unanswered={view?.unanswered_follow_ups?.[j.id]}
                members={employees} name={name} open={seq => openChat(room.slug, seq)} />
              {j.message_source && (
                <button type="button" className="task-source-link" onClick={() => openChat(room.slug, j.message_source!.seq)}>
                  Source message #{j.message_source.seq}
                </button>
              )}
              {j.from && (
                <p className="company-note">
                  From {j.from} · Goal v{jobs.find(job => job.id === j.from)?.goal_version ?? 1} · {j.source}
                  {j.state === "queued" && (j.handoff_offer
                    ? " · Opened for team claims by " + name(j.handoff_offer.actor)
                    : " · Waiting for " + name(d.lead) + " to assign or open for claims")}
                </p>
              )}
              {(j.from || j.supersedes || j.replacement) && (
                <WorkComparison job={j} jobs={jobs} teams={teams} name={name} room={room.slug} server={room.server_id} self={self} />
              )}
              {j.writes.length > 0 && <p className="company-note mono">{j.writes.join(" · ")}</p>}
              {j.usage && (owner || self?.role === "lead" || (actor && actor === j.worker)) && (
                <p className="company-note tabular">
                  Tokens · {j.usage.input_tokens ?? "Unknown"} in · {j.usage.cached_input_tokens ?? "Unknown"}{" "}
                  cached · {j.usage.output_tokens ?? "Unknown"} out
                </p>
              )}
              {j.feedback && <p className="company-note">Review · {j.feedback}</p>}
              <ReviewHistory item={j} name={name} />
              {j.supersedes && (
                <details className="task-change">
                  <summary>Replaces {j.supersedes.id} v{j.supersedes.version} · Change #{j.supersedes.revision}</summary>
                  <TaskChange previous={jobs.find(job => job.id === j.supersedes?.id)} name={name} />
                </details>
              )}
              {j.replacement && (
                <div className="task-change">
                  <strong>Waiting for {name(j.worker)} to stop</strong>
                  <p>Next · Goal v{j.replacement.goal_version ?? 1} · {j.replacement.title}</p>
                  <p>New check · {j.replacement.acceptance}</p>
                  {j.replacement.requirements && <p>{requirementsLabel(j.replacement.requirements)}</p>}
                  {j.replacement.constraints?.map((rule,i) => <p key={rule}>New constraint {i+1} · {rule}</p>)}
                  <p>Proposed writes · {j.replacement.writes.join(", ") || "Read only"}</p>
                </div>
              )}
              {view?.approvals?.[j.id] && <DeliveryStatus card={view.approvals[j.id]!} />}
              {(j.state !== "queued" || !j.signed_by) && <ReviewMeter item={ballot(j)} panel={peerSignoff(j)} />}
              {j.state === "review" && (j.excluded_votes?.length || ballot(j) !== j) ? (
                <p className="company-note">A previous reviewer changed. Only eligible votes count toward this decision.</p>
              ) : null}
              {missingPeers(j) > 0 && (
                <p className="company-note" role="status">
                  {missingPeers(j)} more independent {missingPeers(j) === 1 ? "reviewer needed" : "reviewers needed"}.
                  {j.review_policy?.reviewers
                    ? " Reconnect the selected reviewers and check their review access."
                    : " Invite a lead with review access to this channel."}
                </p>
              )}
              <div className="review-actions">
                <Reviewers
                  previous={j.state === "queued"}
                  panel={peerSignoff(j)}
                  item={ballot(j)}
                  members={members}
                  name={name}
                  signer={j.signed_by ?? (peerSignoff(j) ? "" : j.reviewer ?? "")}
                />
                <div className="company-row company-actions">
                  {canAsk(j, d) && (
                    <button type="button" className="btn" onClick={() => begin({ op: "follow_up", team: d, job: j })}
                      disabled={followHeld || !up(j.worker)}
                      title={followUpBlocker(employees.find(m => m.member_id === j.worker), followHeld) || undefined}>
                      <MessageCircleQuestion size={14} aria-hidden />
                      Follow up
                    </button>
                  )}
                  {mayVote(j) && (
                    <>
                      <button
                        className="btn btn-primary"
                        onClick={() => begin({ op: "vote", team: d, job: j })}
                      >
                        {myVote(j) ? "Change vote" : "Peer review"}
                      </button>
                      {myVote(j) && (
                        <button className="btn" onClick={() => begin({ op: "withdraw", team: d, job: j })}>
                          Withdraw vote
                        </button>
                      )}
                    </>
                  )}

                  {view?.approvals?.[j.id]?.question_id ? (
                    <button
                      type="button"
                      className="btn"
                      onClick={() =>
                        openChat(view.approvals![j.id]!.chat, view.approvals![j.id]!.message_seq)
                      }
                    >
                      Open decision card
                    </button>
                  ) : (
                    j.state === "review" &&
                    !readonly &&
                    !locked &&
                    view?.approvals?.[j.id] &&
                    (owner || actor === j.worker || actor === j.reviewer) && (
                      <button
                        type="button"
                        className="btn"
                        onClick={() => setDelivery(view.approvals![j.id])}
                      >
                        {peerSignoff(j) ? "Request merge permission" : "Request decisions"}
                      </button>
                    )
                  )}
                  {!readonly && !locked && access.execute && actor === j.worker && j.state === "assigned" && (
                    <button
                      className="btn btn-primary"
                      onClick={() => begin({ op: "start", team: d, job: j })}
                    >
                      Start work
                    </button>
                  )}
                  {!readonly &&
                    !locked &&
                    actor === j.worker &&
                    j.state === "working" &&
                    proposalTaskActions(board?.disputes, j).submit && (
                      <button
                        className="btn btn-primary"
                        onClick={() => begin({ op: "submit", team: d, job: j })}
                      >
                        Submit for review
                      </button>
                    )}
                  {!readonly &&
                    !locked &&
                    !peerSignoff(j) &&
                    (owner || (actor && canReview(actor))) &&
                    actor !== j.worker &&
                    actor === (j.reviewer ?? d.lead) &&
                    j.state === "review" && (
                      <>
                        <button
                          className="btn btn-primary"
                          disabled={!!peersPending(j)}
                          title={peersPending(j) ? "Peer approval required" : undefined}
                          onClick={() => begin({ op: "accept", team: d, job: j })}
                        >
                          Accept
                        </button>
                        <button className="btn" onClick={() => begin({ op: "return", team: d, job: j })}>
                          Return
                        </button>
                      </>
                    )}
                  {!readonly &&
                    !owner &&
                    actor &&
                    !locked &&
                    j.state === "queued" &&
                    !j.blocked_by &&
                    !j.waiting_for?.length &&
                    !j.duplicate_of &&
                    up(actor) &&
                    !isBusy(actor) &&
                    access.execute &&
                    !j.review_policy?.reviewers?.includes(actor) &&
                    (actor === d.lead || d.staff.includes(actor)) &&
                    (!j.from || j.handoff_offer || (access.dispatch && actor === d.lead)) && (
                      <button
                        className="btn btn-primary"
                        onClick={() => begin({ op: "claim", team: d, job: j })}
                      >
                        Claim
                      </button>
                    )}
                  {manage && !locked && j.state === "queued" && !j.waiting_for?.length && !j.duplicate_of && j.from && !j.handoff_offer && (
                    <button className="btn" onClick={() => begin({ op: "offer_handoff", team: d, job: j })}>
                      Open for team claims
                    </button>
                  )}
                  {manage && !locked && j.state === "queued" && !j.waiting_for?.length && !j.duplicate_of && (
                    <button className="btn" onClick={() => begin({ op: "assign", team: d, job: j })}>
                      Assign
                    </button>
                  )}
                  {rights.revise && !locked && isLive(j) && j.state !== "stopping" && (
                    <>
                      {proposalTaskActions(board?.disputes, j).revise && (
                        <button className="btn" onClick={() => begin({ op: "revise", team: d, job: j })}>
                          Change task
                        </button>
                      )}
                      {proposalTaskActions(board?.disputes, j).cancel && (
                        <button
                          className="btn btn-ghost"
                          onClick={() => begin({ op: "cancel", team: d, job: j })}
                        >
                          Cancel task
                        </button>
                      )}
                    </>
                  )}
                  {!readonly && (owner || actor === j.worker) && j.state === "stopping" && (
                    <button className="btn" onClick={() => begin({ op: "stopped", team: d, job: j })}>
                      Verify stop
                    </button>
                  )}
                  {manage && !locked && j.state === "accepted" && teams.length > 1 && (
                    <button className="btn" onClick={() => begin({ op: "handoff", team: d, job: j })}>
                      <ArrowRightLeft size={13} />
                      Hand off
                    </button>
                  )}
                </div>
              </div>
            </div>
          ))}
        {work.some((j) => j.state === "cancelled") && (
          <details className="company-note">
            <summary>Cancelled tasks</summary>
            {work
              .filter((j) => j.state === "cancelled")
              .map((j) => (
                <details className="task-change" data-focused={j.id === focus} key={j.id}>
                  <summary>{j.id} · {j.title}{j.superseded_by && " → " + j.superseded_by}</summary>
                  <TaskChange previous={j} name={name} />
                  <TaskFollowUps items={view?.follow_ups?.[j.id]} members={employees} name={name}
                    open={seq => openChat(room.slug, seq)} />
                </details>
              ))}
          </details>
        )}
        {teams.filter((t) => t.parent === d.id).map((t) => teamSection(t, depth + 1))}
      </section>
    );
  }

  const canPlan = !!view && canOpen && (owner || !!actor && up(actor) && (!board || director));
  const confirmedPlans=board?.plans??[];
  const byID=new Map(jobs.map(job=>[job.id,job]));
  const planDialog=planning && view && <ProjectPlan
    key={JSON.stringify([room.server_id,room.slug,actor])}
    context={{
      owner,actor:actor??"",version:board?.goal_version??1,objective:board?.objective??"",
      director:board?.director??"",teams,jobs,held:followHeld||!canPlan,
      leads:employees.filter(m=>up(m.member_id) && (!reserved.has(m.member_id)||m.member_id===board?.director) &&
        canLead(view,m.member_id)).map(m=>m.member_id),
    }}
    name={name} close={()=>setPlanning(false)}
    commit={async action=>{
      if (!canPlan || followHeld) throw new Error("Check your planning role and the channel status.");
      try{
        const saved=await request<View>(path,{
          method:"POST",headers:owner?{"X-Hakengaisya-Owner":"board"}:{"X-Hakengaisya-Member":"board"},
          body:JSON.stringify(action),
        });
        if (!saved.receipt || !saved.board) throw new Error("Check Work for the latest plan before retrying.");
        update(saved);
        setShow(true);
        const teams = action.departments.length;
        const tasks = action.tasks.length;
        setNotice(saved.receipt.reused ? "Plan already queued. Showing the latest board." :
          "Plan confirmed · "+teams+(teams===1?" new department":" new departments")+" · "+tasks+(tasks===1?" task queued":" tasks queued"));
        setPlanning(false);
      }finally{
        setRetry(n=>n+1);
      }
    }}/>;
  if (!board && !error && !draft && !planning)
    return (
      <div className="work-start">
        <div className="work-icon">
          <BriefcaseBusiness size={26} />
        </div>
        <h2>{view ? (canOpen ? "Start a project" : "No project yet") : "Loading board…"}</h2>
        {view && (
          <>
            <p>
              {locked
                ? "Work is on hold until the channel resumes or a new chat turn is available."
                : !canOpen
                  ? "The owner or a member with planning access can open a project here."
                  : owner
                    ? "Choose a project director, define the goal and divide work across teams."
                    : access.intake
                      ? "Register your first task or open a project to organize a team. You will be the project director."
                      : "Open a project to organize a team. You will be the project director."}
            </p>
            {canOpen && !locked && (
              <div className="form-buttons">
                {owner ? (
                  <button className="secondary" onClick={onInvite}>
                    <UserPlus />
                    Invite member
                  </button>
                ) : access.intake && (
                  <button className="secondary" onClick={() => begin({ op: "intake" })}>
                    <BriefcaseBusiness />
                    Register my task
                  </button>
                )}
                {canPlan && !followHeld && <button className="secondary" onClick={()=>setPlanning(true)}>
                  <Network/>Plan project
                </button>}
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
      {planDialog}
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
              disabled={!view || !canOpen || locked}
              onClick={() => begin({ op: "open" })}
            >
              <CirclePlus size={14} />
              Open project
            </button>
          </>
        )}
        {show && (
          <button type="button" className="icon-btn" title="Refresh work status" aria-label="Refresh work status"
            onClick={() => { refreshRoster(); setRetry(n => n + 1); }}>
            <RefreshCw size={15} />
          </button>
        )}
      </div>
      {list?.error && (
        <div className="company-notice" role="status">Wait reasons unavailable. Refresh work status to try again.</div>
      )}
      {notice && (
        <div className="company-notice" role="status">
          {notice}
        </div>
      )}
      {room.paused && locked && !readonly && (
        <div className="company-notice" role="status">
          You can still confirm stopped work.
        </div>
      )}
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
        <div className="company-scroll" ref={scrollPanel}>
          <div className="company-row company-director">
            <FolderKanban size={15} />
            <span className="company-title">
              <button
                className="company-lead"
                disabled={!owner || readonly}
                title={owner ? "Replace director" : undefined}
                onClick={() => begin({ op: "director", member: board.director })}
              >
                {name(board.director)}
                {board.director === "human_"+room.slug ? " · temporary" : up(board.director) ? "" : " (offline)"}
              </button>
              <small>Project director</small>
            </span>
            {owner && !readonly && (
              <button className="btn" onClick={onInvite}>
                <UserPlus size={14} />
                Invite
              </button>
            )}
            {canPlan && !followHeld && <button className="btn" onClick={()=>setPlanning(true)}>
              <Network size={14}/>Plan project
            </button>}
            {canOpen && access.intake && director && !teams.length && !locked && (
              <button className="btn btn-primary" onClick={() => begin({ op: "intake" })}>
                Register my task
              </button>
            )}
            {canOpen && !locked && (director || myTeams.length > 0) && (
              <button className="btn" onClick={() => begin({ op: "department" })}>
                <Plus size={14} />
                Department
              </button>
            )}
          </div>
          {owner && revoked.length > 0 && <section className="company-handoffs" aria-label="Revoked access">
            <strong><ArrowRightLeft size={15} aria-hidden/>Work handoff needed</strong>
            <p>Open Member access → Review former seats to release selected positions together.</p>
            <p>Access ended. Each conversation stays reserved until its last position is released.</p>
            {revoked.map(({member_id:id}) => {
              const leads = teams.filter(d => d.lead === id);
              const isDirector = board.director === id;
              const retained = jobs.some(j => isLive(j) && (j.worker === id || j.replacement?.worker === id));
              return <div key={id}>
                <strong>{name(id)}</strong>
                {retained && <p>Finish or transfer this employee’s outstanding work first.</p>}
                {isDirector && leads.length > 1 && <p>Reassign extra departments before changing the director.</p>}
                {isDirector && leads.length === 1 && !leads[0]?.parent && <p>For one successor, replace the director first. Then choose that director as lead.</p>}
                <div className="company-actions">
                  {isDirector && <button className="btn" disabled={locked || readonly || leads.length > 1}
                    onClick={() => begin({ op:"director", member:id })}>Replace director</button>}
                  {leads.map(team => <button key={team.id} className="btn" disabled={locked || readonly}
                    onClick={() => begin({ op:"lead", team })}>Replace lead · {team.name}</button>)}
                  {teams.filter(d => d.staff.includes(id)).map(team => <button key={team.id} className="btn"
                    disabled={locked || readonly || retained} onClick={() => begin({ op:"release", team, member:id })}>
                    Release employee · {team.name}
                  </button>)}
                </div>
              </div>;
            })}
          </section>}
          {(owner || (!readonly && self?.role === "lead")) && (
            <GoalHistory
              goals={goals}
              name={name}
              department={id => teams.find(team => team.id === id)?.name ?? id}
              edit={owner && !readonly ? () => begin({ op: "revise_goal" }) : undefined}
            />
          )}
          {(owner||director||myTeams.length>0) && confirmedPlans.length>0 &&
            <details className="pp-receipts" key={room.slug}>
              <summary>Project plans · {confirmedPlans.length}</summary>
              {[...confirmedPlans].reverse().map(plan=>
                <section key={plan.revision}>
                  <strong>Plan #{plan.revision} · {name(plan.actor)} · {Object.keys(plan.tasks).length} {Object.keys(plan.tasks).length===1?"task":"tasks"}</strong>
                  {Object.values(plan.tasks).map(id=>{
                    const original=byID.get(id);
                    if(!original)return <small key={id}>{id} · Task unavailable</small>;
                    const current=original.superseded_by?latestReplacement(jobs,original.id):undefined;
                    const j=current?byID.get(current.id)??original:original;
                    const team=teams.find(t=>t.id===j.department);
                    return <button key={original.id} type="button" disabled={!team} onClick={()=>{
                      if (!team) return;
                      setShow(true);
                      focusPlanTask(j.id);
                      if (planFocus===j.id) scrollPanel.current?.querySelector<HTMLElement>("[data-focused=true]")?.scrollIntoView({block:"start"});
                    }}>
                      <span>{j.id} · {j.title}<small>{team?.name??"Former team"} · Goal v{j.goal_version??1} · {states[j.state]}{current?" · Replaces "+original.id:""}</small></span>
                      <ChevronRight size={15}/>
                    </button>;
                  })}
                </section>
              )}
            </details>}
          {!room.archived && (owner || (access.plan && access.dispatch && myTeams.length > 0)) && (
            <UpcomingWork owner={owner} key={JSON.stringify([room.slug,owner,self?.id,self?.seats,self?.work])}
              room={room.slug} refresh={refresh + retry + (view?.revision ?? 0)} name={name}
              goals={owner || (!readonly && self?.role === "lead") ? board.goals : undefined}
              onLoaded={() => pendingJump.current?.settle("plans")}
              openTodo={(slug,item,title) => {
                if (!rooms.some(r => r.slug === slug && r.server_id === room.server_id && r.channel_type === "roadmap" &&
                  r.title === title && !r.archived && !r.paused)) return false;
                openChecklist(slug,item);
                return true;
              }}
              jobs={jobs} open={next => { setNotice(""); focusBlocker(next); }}
              revision={view?.revision ?? 0} candidates={department => {
                const group = teams.find(t => t.id === department);
                if (!group) return [];
                return [...new Set([group.lead,...group.staff])].filter(Boolean).map(id => ({
                  id, label:name(id), blocked: !up(id) ? unavailableReason(id) :
                    !executable(id) ? "No execution access" : isBusy(id) ? "Busy" : undefined,
                }));
              }}
              team={id => teams.find(t => t.id === id)?.name ?? "Former team"} />
          )}
          {teams.length === 0 && (
            <p className="company-note">
              {director && canOpen
                ? "Choose a connected member with planning or dispatch access to lead the first department."
                : "Waiting for the director to organize this project."}
            </p>
          )}
          {teams.filter((t) => !t.parent).map((t) => teamSection(t))}
          {(!!board.disputes?.length || (owner && !readonly)) && (
            <DisputeDesk
              disputes={board.disputes ?? []}
              jobs={jobs}
              teams={teams}
              name={name}
              up={up}
              unavailableReason={unavailableReason}
              owner={owner && !readonly}
              room={room.slug}
              send={sendDispute}
              createSpike={(spike) => begin({ op: "create", spike })}
            />
          )}
        </div>
      )}
      {delivery && (
        <DeliveryRequest
          task={delivery}
          rooms={rooms}
          owner={owner}
          close={() => setDelivery(undefined)}
          done={openChat}
        />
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
              <button type="button" disabled={busy} aria-label="Close" className="icon-btn" onClick={() => exit()}>
                <X size={16} />
              </button>
            </header>
            <small>
              #{room.slug}
              {draft.team ? " / " + draft.team.name : ""}
              {draft.job ? " / " + draft.job.id + " v" + draft.job.version : ""}
            </small>
            {draft.fromTopology && op !== "assign" && <p className="company-note">{op === "follow_up"
              ? "After sending, return to this task in Work topology."
              : "After saving, follow this assignment in Work topology."}</p>}
            {staleSeats && <div role="alert" className="company-error">
              {error || "This department or request changed."} Reopen the current team before continuing.
            </div>}
            {draft.seatIntent && !staleSeats && <small>{selectedTeam?.staff.length} of {selectedTeam?.capacity} staff seats filled · Supervisor {name(draft.seatIntent.supervisor)}</small>}
            {staleAssignment && <div role="alert" className="company-error">
              {error || "This task is no longer ready to assign or its goal changed."} Reopen it in Work.
            </div>}
            {op === "assign" && draft.job && <div className="task-source">
              <strong>{draft.job.title}</strong>
              <small>Goal v{draft.job.goal_version ?? 1} · {draft.job.acceptance}</small>
              <small>The employee receives the assignment and starts work separately.</small>
            </div>}
            {staleGoal && <div role="alert" className="company-error">The project goal changed. Reopen it to review the current version.</div>}
            {staleCancel && <div role="alert" className="company-error">This task changed. Reopen the current task before cancelling.</div>}
            {staleReturn && <div role="alert" className="company-error">This review or your access changed. Reopen the current task before returning it.</div>}
            {staleRevision && <div role="alert" className="company-error">This assignment or its goal changed. Reopen the task before saving.</div>}
            {op === "open" && !owner && (
              <p className="company-note">You will direct this project from your current seat.</p>
            )}
            {op === "follow_up" && draft.job && (
              <>
                <div className="task-source">
                  <strong>{draft.job.title}</strong>
                  <span className="task-follow-target">
                    {name(draft.job.worker)} · {followTarget?.client_type} · {sessionLabel(followTarget)}
                  </span>
                  <small>Goal v{draft.job.goal_version ?? 1} · {draft.job.acceptance}</small>
                </div>
                {unanswered > 0 && <p className="company-note">
                  {unanswered} awaiting reply on this assignment.
                </p>}
                <label>
                  Question for {name(draft.job.worker)}
                  <textarea className="input" name="note" rows={4} maxLength={1200} required
                    aria-describedby="follow-up-hint" placeholder="What would you like to check?" />
                </label>
                <p className="company-note" id="follow-up-hint">
                  Visible in #{room.slug}. Only {name(draft.job.worker)} is mentioned. The task stays unchanged.
                </p>
                {followError && <div role="alert" className="company-error">{followError}</div>}
              </>
            )}
            {op === "offer_handoff" && draft.job && (
              <>
                <strong>{draft.job.title}</strong>
                <p className="company-note">From {draft.job.from} · {draft.job.source}</p>
                <p>Eligible employees in {draft.team?.name} can claim this task. The first claim reserves it.</p>
              </>
            )}
            {op === "claim" && (
              <p>Claim {draft.job?.title}? Start work separately after the assignment is confirmed.</p>
            )}
            {op === "intake" && (
              <p className="company-note">
                Register your task and choose who reviews the delivery.
              </p>
            )}
            {op === "remove_department" && (
              <p>Remove the empty department “{draft.team?.name}” from this project?</p>
            )}
            {draft.spike && (
              <p className="company-note">
                Spike task from a split verdict. Choose the department that investigates it
                {draft.spike.previous ? `; it replaces the cancelled ${draft.spike.previous}` : ""}.
                <input type="hidden" name="request_id" value={draft.spike.request_id} />
              </p>
            )}
            {(op === "open" || op === "department" || op === "rename_department" || needsScope) && (
              <label>
                {op === "department" || op === "rename_department"
                  ? "Department name"
                  : op === "open"
                    ? "Project goal"
                    : "Task objective"}
                <input
                  className="input"
                  autoFocus
                  name="title"
                  required
                  maxLength={op === "department" || op === "rename_department" ? 60 : 500}
                  defaultValue={
                    op === "rename_department"
                      ? draft.team?.name
                      : op === "revise"
                        ? draft.job?.title
                        : (draft.spike?.title ?? "")
                  }
                />
              </label>
            )}
            {owner && op === "open" && (
              <details className="goal-opening">
                <summary>Project requirements (optional)</summary>
                <GoalFields />
              </details>
            )}
            {owner && op === "revise_goal" && draft.goal && <GoalFields goal={draft.goal} impact={goalImpact} />}
            {owner && op === "revise" && draft.goal && draft.job && (
              <GoalFields goal={draft.goal} task={draft.job.id} impact={goalImpact} />
            )}
            {op === "department" && (
              <label>
                Reports to
                <select
                  name="parent"
                  className="input"
                  value={parent}
                  onChange={(e) => setParent(e.target.value)}
                >
                  {director && <option value="">Project director</option>}
                  {myTeams.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name} · {name(t.lead)}
                    </option>
                  ))}
                </select>
              </label>
            )}
            {owner && (op === "director" || op === "lead") && teams.some(d => d.staff.length > 0) &&
              <p className="company-note">Choosing someone already on a team? Release them from that team first, then select their connected session with planning or dispatch access.</p>}
            {placing && !staleSeats && <p className="company-note">{managerChoices.length
              ? "Choose an employee already in this channel. Adding them to the team leaves tasks and access unchanged."
              : "No unassigned employee with execution access is online in this channel."}</p>}
            {(op === "department" ||
              (op === "open" && owner) ||
              op === "staff" ||
              op === "lead" ||
              op === "director") && (
              <label>
                {op === "open" || op === "director"
                  ? "Project director"
                  : op === "department" || op === "lead"
                    ? "Department lead"
                    : "Available employee"}
                <select name="member" required className="input" key={parent}
                  disabled={staleSeats || (placing && !managerChoices.length)}
                  value={placing ? (invalidPlacement ? "" : worker) : undefined}
                  onChange={placing ? e => { setWorker(e.target.value); setPlacementLost(false); } : undefined}>
                  <option value="">Select a connected session</option>
                  {canChooseDirector && board && (
                    <option value={board.director}>{name(board.director)} · Project director</option>
                  )}
                  {managerChoices.map((m) => (
                    <option key={m.member_id} value={m.member_id}>
                      {name(m.member_id)} · {m.client_type}
                    </option>
                  ))}
                </select>
                {placing && placementLost && !staleSeats && <span role="alert" className="company-error">
                  This employee became unavailable. Choose again.
                </span>}
                {owner && !placing && !managerChoices.length && !canChooseDirector && (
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
            {(op === "department" || op === "capacity" || op === "request_capacity") && (
              <label>
                {op === "request_capacity" ? "Requested total seats" : "Employee seats"}
                <input
                  name="capacity"
                  disabled={staleSeats}
                  className="input"
                  type="number"
                  min={op === "request_capacity" ? (draft.team?.capacity ?? 0) + 1 : Math.max(selectedTeam?.staff.length ?? 0, 1)}
                  max={1000}
                  defaultValue={op === "request_capacity" ? (draft.team?.capacity ?? 0) + 1 : draft.team?.capacity ?? 2}
                  required
                />
              </label>
            )}
            {op === "request_capacity" && (
              <p className="company-note">Your supervisor or the owner can approve more seats. Reasons are visible in this channel.</p>
            )}
            {(op === "review_capacity" || op === "approve_capacity" || op === "decline_capacity" || op === "withdraw_capacity") && draft.team?.capacity_request && (
              <div className="company-request-review">
                <strong>{draft.team.capacity_request.current} → {draft.team.capacity_request.requested} seats</strong>
                <p>{name(draft.team.capacity_request.requested_by)} · {draft.team.capacity_request.reason}</p>
                {op === "review_capacity" && <p className="company-note">Approval raises the staff limit. The lead chooses employees separately.</p>}
                {op === "approve_capacity" && <p className="company-note">This raises the seat limit. The lead still chooses employees. No invitations or sessions will start.</p>}
              </div>
            )}
            {(op === "request_capacity" || op === "decline_capacity") && (
              <label>
                {op === "request_capacity" ? "Why are more seats needed?" : "Reason for declining"}
                <textarea className="input" name="note" rows={3} maxLength={500} required disabled={staleSeats} />
              </label>
            )}
            {op === "release" && (
              <>
                {releasingRevoked
                  ? <p>Release <strong>{name(draft.member ?? "")}</strong> from this department. Access stays revoked. The last handoff frees the old seat.</p>
                  : <p>Return <strong>{name(draft.member ?? "")}</strong> to the channel pool.
                    This frees one staff seat. Channel access and the employee's session stay unchanged.</p>}
                {!!draft.seatIntent?.prepared && <p className="company-note">
                  A prepared brief still names this employee. Check Upcoming work before dispatching.
                </p>}
              </>
            )}
            {op === "create" && !draft.team && (
              <label>
                Department
                <select name="department" className="input" required>
                  <option value="">Choose a department</option>
                  {teams.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name} · {name(t.lead)}
                    </option>
                  ))}
                </select>
              </label>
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
                <RequirementsForm original={op === "revise" ? draft.job?.requirements : undefined} />
                <label>
                  Completion check
                  <input
                    className="input"
                    name="acceptance"
                    required
                    maxLength={500}
                    defaultValue={op === "revise" ? draft.job?.acceptance : (draft.spike?.acceptance ?? "")}
                  />
                </label>
                <label>
                  Task constraints (optional)
                  <textarea
                    className="input"
                    name="constraints"
                    rows={2}
                    maxLength={6011}
                    placeholder="One rule per line. Include only rules this task needs."
                    defaultValue={op === "revise" ? draft.job?.constraints?.join("\n") : ""}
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
            {(inputChoices.length > 0 || (op === "revise" && !!draft.job?.depends_on?.length)) && (
              <details className="task-inputs" open={!!draft.job?.depends_on?.length || undefined}>
                <summary>Prerequisite tasks · {inputs.length} selected</summary>
                <small>Choose up to 12 deliveries from {selectedTeam?.name}. Other teams use handoffs.</small>
                {op === "revise" && draft.job?.depends_on &&
                  (inputs.length !== draft.job.depends_on.length || draft.job.depends_on.some(id => !inputs.includes(id))) && (
                  <p className="task-input-diff">
                    Previous · {draft.job.depends_on.join(", ")}<br />
                    Proposed · {inputs.join(", ") || "No prerequisites"}
                  </p>
                )}
                <div className="task-input-list">
                  {inputChoices.map(job => (
                    <label key={job.id}>
                      <input type="checkbox" checked={inputs.includes(job.id)}
                        disabled={!inputs.includes(job.id) && (inputs.length >= 12 || job.state === "cancelled" || job.state === "stopping")}
                        onChange={e => setInputs(e.target.checked ? [...inputs, job.id] : inputs.filter(id => id !== job.id))} />
                      <span>{job.id} · {job.title} <small>{states[job.state]}</small></span>
                    </label>
                  ))}
                </div>
              </details>
            )}
            {pendingInputs && <p className="company-note">This task will wait in the queue. No employee is reserved until all inputs are accepted.</p>}
            {op === "assign" && !staleAssignment && canManageSelected && !draft.job?.dispute && draft.job?.requirements && view && (
              <details className="company-note" open={!draft.fromTopology && !canAddAndAssign}>
                <summary>Compare employees</summary>
                <AssignmentEvidence
                  room={room.slug}
                  task={draft.job.id}
                  held={reviewHold}
                  version={draft.job.version}
                  revision={view.revision}
                  requirements={draft.job.requirements}
                  name={name}
                  roster={comparisonKey}
                  choice={worker}
                  onPool={setCompared}
                  onChoose={(id,fromPool)=>{
                    if (fromPool && !pool.some(m=>m.member_id===id)) return;
                    setWorker(id);
                    setAddToTeam(fromPool);
                    const form = dialog.current;
                    const compare = form?.querySelector<HTMLDetailsElement>("details:has(.assignment-evidence)");
                    if (compare) compare.open = false;
                    form?.querySelector<HTMLSelectElement>("select[name=worker]")?.focus();
                  }}
                />
              </details>
            )}
            {needsWorker && canManageSelected && selectedTeam && !pendingInputs && (
              <label>
                Employee
                <select
                  name="worker"
                  disabled={staleAssignment}
                  className="input"
                  required={op === "assign"}
                  value={worker}
                  onChange={e => {
                    setWorker(e.target.value);
                    setAddToTeam(op === "assign" && pool.some(m => m.member_id === e.target.value));
                  }}
                >
                  <option value="">{op === "assign" ? "Select employee" : "Let the lead assign"}</option>
                  {pool.length > 0 && <optgroup label="Available in this channel">
                    {pool.map(m => <option key={m.member_id} value={m.member_id}>
                      {name(m.member_id)} · Add to team
                    </option>)}
                  </optgroup>}
                  {selectedTeam &&
                    [selectedTeam.lead, ...selectedTeam.staff].map((id) => (
                      <option
                        key={id}
                        value={id}
                        disabled={
                          !up(id) || !executable(id) ||
                          isBusy(id) || !!reviewHold(id) ||
                          (op === "assign" && draft.job?.review_policy?.reviewers?.includes(id))
                        }
                      >
                        {name(id)}
                        {id === selectedTeam.lead ? " · Lead" : ""}
                        {!up(id)
                          ? " · " + unavailableReason(id)
                          : !executable(id)
                            ? " · No execution access"
                            : reviewHold(id)
                              ? " · " + reviewHold(id)
                              : isBusy(id)
                                ? " · Busy"
                                : id === draft.job?.worker
                                  ? " · Keep employee"
                                  : ""}
                      </option>
                    ))}
                </select>
              </label>
            )}
            {op === "assign" && selectedTeam && !staleAssignment && !invalidWorker && (
              addToTeam && worker ? <div className="company-placement" role="status">
                <UserPlus size={17} aria-hidden />
                <div><strong>Add {name(worker)} to {selectedTeam.name}</strong>
                  <p>{selectedTeam.staff.length + 1} of {selectedTeam.capacity} staff seats filled after assignment · Reports to {name(selectedTeam.lead)}</p>
                  <small>Uses the existing channel seat. Access stays unchanged.</small>
                </div>
              </div> : canAddAndAssign && pool.length > 0 && !worker
                ? <small>{pool.length} available in this channel · Choose one to fill a vacancy and assign this task.</small>
                : null
            )}
            {invalidWorker && <p role="alert">The selected employee is no longer available. Choose again.</p>}
            {op === "revise" && !canManageSelected && draft.job?.worker && (
              <p className="company-note">This revision will queue the replacement without assigning an employee.</p>
            )}
            {needsScope && (op !== "revise" || owner) && (
              <PolicyForm
                name={name}
                original={op === "revise" ? draft.job?.review_policy : undefined}
                employees={employees.filter(
                  (m) => canReview(m.member_id) && (op !== "intake" || m.member_id !== actor),
                )}
              />
            )}
            {op === "withdraw" && (
              <p>Withdraw your review of {draft.job?.title}? The approval count will be recalculated.</p>
            )}
            {op === "vote" && (
              <label>
                Your assessment
                <select
                  className="input"
                  name="decision"
                  required
                  defaultValue={myVote(draft.job)?.decision ?? ""}
                >
                  <option disabled value="">
                    Choose a verdict
                  </option>
                  <option value="approve">Approve</option>
                  <option value="changes">Request changes</option>
                </select>
              </label>
            )}
            {op === "start" && (
              <p>
                Start “{draft.job?.title}” within{" "}
                {draft.job?.writes.length ? draft.job.writes.join(", ") : "a read-only scope"}?
              </p>
            )}
            {op === "submit" && (
              <label>
                Deliverable reference
                <input className="input" required maxLength={500} name="result" />
              </label>
            )}
            {(op === "vote" || op === "accept" || op === "return") && (
              <>
                {op === "return" && draft.job?.constraints?.length ? (
                  <>
                    <p className="company-note">Submitted · {draft.job.result} · {draft.job.evidence}</p>
                    <FailedCheck key={draft.job.id + "-" + draft.job.version}
                      acceptance={draft.job.acceptance} rules={draft.job.constraints}/>
                  </>
                ) : (
                  <p className="company-note">
                    Check {draft.job?.acceptance} against {draft.job?.result} · {draft.job?.evidence}
                  </p>
                )}
                <label>
                  Review note{requiredReview.note ? "" : " (optional)"}
                  <input
                    className="input"
                    required={requiredReview.note}
                    maxLength={500}
                    name="note"
                    defaultValue={op === "vote" ? myVote(draft.job)?.note : undefined}
                  />
                </label>
              </>
            )}
            {(op === "vote" || op === "submit" || op === "accept" || op === "return") && (
              <label>
                {op === "return" ? "Evidence and steps to reproduce" : "Verification evidence"}
                {requiredReview.evidence ? "" : " (optional)"}
                <input
                  className="input"
                  required={requiredReview.evidence}
                  maxLength={500}
                  name="evidence"
                  defaultValue={op === "vote" ? myVote(draft.job)?.evidence : undefined}
                />
              </label>
            )}
            {op === "cancel" && <p>Cancel “{draft.job?.title}” without pausing the room?</p>}
            {op === "revise" && draft.job && (
              <div className="task-change">
                <strong>Changing {draft.job.id} v{draft.job.version} · Goal v{draft.job.goal_version ?? 1}</strong>
                {draft.goalVersion !== (draft.job.goal_version ?? 1) && (
                  <p>The revised brief will use the current goal v{draft.goalVersion}. Check the latest requirements.</p>
                )}
                <p>Current check · {draft.job.acceptance}</p>
                <p>Current writes · {draft.job.writes.join(", ") || "Read only"}</p>
                <p>Other tasks currently working · {jobs.filter(j => j.id !== draft.job?.id && j.state === "working").length}</p>
              </div>
            )}
            {(op === "cancel" || op === "revise") && draft.job && !draft.job.dispute &&
              view && !staleRevision && !staleCancel && (owner || (access.plan && access.dispatch && selectedTeam?.lead === actor)) && (
              <PlanImpact key={JSON.stringify([room.slug,owner,actor,draft.job.id,draft.job.version,view.revision,refresh,retry])}
                room={room.slug} task={draft.job.id} version={draft.job.version} revision={view.revision}
                department={draft.job.department} owner={owner} name={name}/>
            )}
            {affected.length > 0 && (
              <div className="task-change task-impact">
                <strong>Dependent tasks · {affected.length}</strong>
                <p>Review each direct input before resuming. Later steps keep waiting for their own prerequisites.</p>
                <ul>
                  {affected.map(({ job, via, depth }) => (
                    <li key={job.id}>
                      <b>{job.id} · {job.title}</b>
                      <small>{depth === 1 ? "Direct input" : "Through " + via}{job.state === "stopping" ? " · Pending replacement" : ""}</small>
                    </li>
                  ))}
                </ul>
              </div>
            )}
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
            {error && !staleAssignment && !staleSeats && (
              <div role="alert" className="company-error">
                {error}
              </div>
            )}
            <footer className="company-row">
              <button type="button" className="btn" disabled={busy} onClick={() => {
                if (draft.seatIntent?.operation === "review_capacity" && op !== "review_capacity" && !staleSeats) {
                  setError("");
                  setDraft({...draft,op:"review_capacity"});
                } else exit();
              }}>
                Back
              </button>
              {op === "review_capacity" ? <>
                <button type="button" className="btn" disabled={staleSeats || busy}
                  onClick={() => setDraft({...draft,op:"decline_capacity"})}>Decline…</button>
                <button type="button" className="btn btn-primary" disabled={staleSeats || busy}
                  onClick={() => setDraft({...draft,op:"approve_capacity"})}>Approve…</button>
              </> : <button
                type="submit"
                className={
                  op === "cancel" || op === "remove_department" ? "btn btn-danger" : "btn btn-primary"
                }
                disabled={busy || readonly || !!followError || staleGoal || staleReturn || staleCancel || staleRevision || staleAssignment || staleSeats || invalidPlacement || invalidWorker ||
                  (op === "assign" && !worker) || (locked && op !== "stopped")}
              >
                {busy ? "Saving…" : op === "assign" && addToTeam ? "Add and assign" : labels[draft.op]}
              </button>}
            </footer>
          </form>
        )}
      </dialog>
    </section>
  );
}
