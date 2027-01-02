export const DEFAULT_TURN_LIMIT = 50;

export type MemberStatus = "online" | "listening" | "thinking" | "working" | "idle" | "offline";

export type MessageKind = "chat" | "proposal" | "decision" | "pass" | "system";

export type PostableKind = "chat" | "proposal" | "decision";

export type ReviewStatus = "" | "pending" | "approved" | "changes_requested" | "blocked";

export type ThemeMode = "dark" | "light";

export type Level = "worker" | "lead" | "owner";
export interface Server {
  max_auto_turns: number;
  id: string;
  name: string;
}
export interface Access {
  id: string;
  name: string;
  role: Level;
  server_id: string;
  channels: string[];
  seats: Record<string, string>;
  writable: Record<string, boolean>;
  /** Resolved work roles of this invitation: its groups' union when any group sets work, else its role's defaults. */
  work?: WorkRole[];
}
// Contract order: plan, execute, review, dispatch.
export type WorkRole = "plan" | "execute" | "review" | "dispatch";
export type TagColor = "violet" | "blue" | "green" | "amber" | "rose";
export interface Tag {
  id: string;
  name: string;
  color: TagColor;
}
export type GitHubScope = "all" | "repo" | "branch" | "pr";
export type GitHubAction = "read" | "push" | "pr_create" | "pr_update" | "pr_review" | "pr_merge" | "issues" | "actions" | "releases" | "admin";
export interface GitHubRule {
  scope: GitHubScope;
  repository?: string;
  branch?: string;
  pull_request?: number;
  actions: GitHubAction[];
}
export interface AccessGroup extends Tag {
  github?: GitHubRule[];
  server_id: string;
  revision: number;
  access_ids?: string[];
  git_push?: { repository: string; branch: string };
  archive_channels?: boolean;
  /** Missing or empty: the group does not affect waking. A member takes the most permissive level its groups set. */
  wake?: WakeLevel;
  /** Missing or empty: the group does not limit posting. A member takes the most permissive level its groups set. */
  speech?: SpeechLevel;
  /** Missing or null: the group does not change work roles. A set (even empty) replaces the invitation role's defaults; sets from several groups add up. */
  work?: WorkRole[] | null;
}
// Most permissive first: priority, normal, mentions; "" means not set.
export type WakeLevel = "" | "normal" | "mentions" | "priority";
// Most permissive first: free, queue, addressed, silent; "" means not set.
export type SpeechLevel = "" | "free" | "queue" | "addressed" | "silent";
export interface Directory {
  groups?: AccessGroup[];
  servers: Server[];
  people?: Access[];
  self?: Access;
}
export type ChannelType = "discussion" | "work" | "review" | "announcement" | "management" | "roadmap";

export type RoadmapStatus = "pending" | "in_progress" | "done";

export interface RoadmapRoute {
  room: string;
  id: string;
  title: string;
  status: RoadmapStatus;
  round: number;
  source_changed?: boolean;
}

export type RequestSource = { room: string; seq: number; id: number; created_at: string; edited_at?: string };
export interface RoadmapItem {
  message_source?: RequestSource;
  message_changed?: boolean;
  routes?: RoadmapRoute[];
  source?: RoadmapRoute;
  delivery_check?: string;
  tasks?: { room: string; id: string; title: string; state: string; round?: number }[];
  completed_at?: string;
  archived_at?: string;
  rework_count?: number;
  completions?: { completed_at?: string; completed_by?: string; unknown_date?: boolean }[];
  id: string;
  phase: string;
  title: string;
  details?: string;
  status: RoadmapStatus;
  position: number;
  updated_by?: string;
  updated_at: string;
}

export type RoadmapChange =
  | { op: "move"; id: string; expected_updated_at: string; phase: string; before_id: string; expected_order: string[] }
  | { op: "capture"; message_source: RequestSource; title: string; details?: string; phase?: string }
  | { op: "route"; id: string; expected_updated_at: string; target_room: string; title: string; phase?: string; details: string; acceptance: string }
  | { op: "add"; title: string; phase?: string; details?: string; status?: RoadmapStatus }
  | { op: "update"; id: string; expected_updated_at?: string; title?: string; phase?: string; details?: string; status?: RoadmapStatus }
  | { op: "reopen"; id: string; status?: "pending" | "in_progress" }
  | { op: "undo"; id: string; expected_completed_at: string }
  | { op: "remove"; id: string };
export type Attention = {
  conversations: number;
  mentions: number;
  blockers: number;
  updates: number;
  urgent: number;
  pending: number;
};
// Routing of human messages that mention nobody; see replyMode.ts.
export type ReplyMode = "duty" | "mentions" | "everyone";
export interface Room {
  comments_enabled?: boolean;
  /** Missing or empty means "duty". */
  reply_mode?: ReplyMode | "";
  /** Access group on duty when reply_mode is "duty"; missing or empty means none. */
  duty_group?: string;
  /** Name of the duty group, sent to members who are not in it. */
  duty_group_name?: string;
  /** Queue member holding the channel's floor; missing when nobody holds it. */
  floor_holder?: string;
  /** Queue members waiting for the floor, in order. */
  floor_line?: string[];
  history_revision?: number;
  first_visible_seq?: number;
  previous_messages?: number;
  cleared_messages?: number;
  cleared_questions?: number;
  attention?: Attention;
  follow_server?: boolean;
  // shared marks the pair a server keeps for every channel without Work feeds of its own.
  feed?: { source: string; purpose: "progress" | "review"; shared?: boolean };
  server_id: string;
  category: string;
  channel_type: ChannelType;
  min_role: Level;

  slug: string;
  title: string;
  topic: string;
  workspace?: string;
  workspaces?: string[];
  join_code?: string;
  paused: boolean;
  archived: boolean;
  max_auto_turns: number;
  auto_turns_used: number;
  latest_seq: number;
  human_last_read_seq: number;
  /** Present only for invited members: their own read position. human_last_read_seq stays the owner's. */
  my_last_read_seq?: number;
  unread_count: number;
  online_count: number;
  member_count: number;
  open_question_count?: number;
  created_at: string;
  updated_at: string;
}

export interface WakeMemberResult {
  unconfirmed_attempt?: string;
  wake_id?: string;
  woken: boolean;
  pending?: boolean;
  member_id: string;
  display_name: string;
  harness?: string;
  conversation_ref?: string;
  pid?: number;
  status: string;
  reason?: string;
}

export function isChatWorker(clientType: string): boolean {
  return ["codex-worker", "omp-worker", "claude-worker", "antigravity-worker"].includes(clientType.trim().toLowerCase());
}

export function supportsAutoResume(clientType: string): boolean {
  const norm = clientType.trim().toLowerCase();
  return ["codex", "codex-worker", "claude-code", "claude-worker", "antigravity", "antigravity-worker", "omp", "omp-worker", "pi", "oh-my-pi"].includes(norm);
}

export interface InviteAgentResult {
  member: Member;
  room: Room;
  spawned: boolean;
  spawn_harness?: string;
  spawn_pid?: number;
  spawn_status?: string;
  join_prompt: string;
  cli_command: string;
}

export function buildQuickJoinCommand(room: Room, meta?: ServerMeta | null): string {
  const code = room.join_code?.trim();
  const appName = meta?.app_name || "Hakengaisya";
  const skillName = meta?.skill_name || "company-room";
  const titlePart =
    room.title && room.title.trim().toLowerCase() !== room.slug.toLowerCase()
      ? `（${room.title}）`
      : "";
  const codePart = code ? `，入群口令 ${code}` : "";
  const joinCall = code
    ? `join_room(room="${room.slug}", join_code="${code}", agent_name="你的角色名", workspace="<你的当前工作区>")`
    : `join_room(room="${room.slug}", agent_name="你的角色名", workspace="<你的当前工作区>")`;
  return `/${skillName} ${room.slug} — Use ${meta?.service || "hakengaisya-room"}. 请加入 ${appName} 房间 #${room.slug}${titlePart}${codePart}。直接调用 ${joinCall}，不要进入其他聊天室。`;
}

export function buildDetailedJoinPrompt(room: Room, meta?: ServerMeta | null): string {
  const code = room.join_code?.trim();
  const appName = meta?.app_name || "Hakengaisya";
  const cliName = meta?.executable?.startsWith("/")
    ? meta.cli_name || "hakengaisya-room"
    : String.raw`& "$env:LOCALAPPDATA\Programs\Hakengaisya\hakengaisya-room.exe"`;
  const codeArg = code ? `, join_code="${code}"` : "";
  const wsLine = room.workspace
    ? `（本房间已绑定工作区：${room.workspace}）`
    : "";
  return `你已受邀加入本地 ${appName} 群聊室 #${room.slug}（${room.title || room.slug}${code ? ` · 入群口令 ${code}` : ""}）${wsLine}：
1. 调用 join_room(room="${room.slug}"${codeArg}, agent_name="你的群昵称", role="分工", client_type="客户端", conversation_ref="当前会话ID", workspace="<你的当前工作区路径>") 入群——请严格进入 #${room.slug}，不要误入其他房间；断线重连后先读 unread_messages（或调用 read_messages(member_id=...)）避免漏消息。
2. 你拥有完整群管权限：用 update_member 改昵称/角色；用 update_room 改频道标题/主题/绑定工作区/轮次上限，或归档已完成频道；用 invite_agent 拉其他人入群（支持 spawn=true 直接拉起本地 CLI）；用 mark_decision 拍板结论。
3. 交流时直接称呼人类成员的 display_name，不要叫“主人”；群聊作为单一汇报通道，进度、权衡、附件、选择题以及需要人类同意/确认/拍板的事项（用 ask_user 问卷卡，确认同意/不同意/待定请传 kind="approval"，不要在普通文本消息里发问以免被刷走，更不要弹私有终端提问框）全部直接发到群里，私有客户端回复只留一行指向群内消息序号即可。
4. 正式交付/审查附带 commit_sha 与 review_status；并发防盲发传 expected_last_seq + abort_if_human=true；无新观点发 kind="pass" 或 mark_read。
5. 改代码或跑测试前调用 set_status(status="working")，发言后保持后台监听（wait_for_messages 或 ${cliName} wait --room ${room.slug} --only-wake --follow），收到 paused 或轮次上限时停下等待。
   - For a personal invitation, even with one room, prefer wait_for_messages(all_channels=true, timeout_sec=30) without room or member_id. Keep after_seqs per room and renew on channels_changed. Use the single-room examples only for owner keys or explicit single-room duty.
   - Use PowerShell for Windows examples. If the installed launcher is unavailable, keep the MCP wait. On the default local Hub use your own stored pairing with --client. Replace the example name. Keep one foreground stream and process its output. --until-wake exits after one matching batch, room event or requested Work check and needs rearming.
   - For an invitation use ${cliName} wait --all-channels --as "<name>" --follow --format jsonl --timeout 30.
   - Codex Desktop, only while joined in a room or on watch duty (normal one-off questions still end the turn): never send a final reply, because a background process cannot wake an ended Desktop turn. Catch up with read_messages(member_id=..., mark_read=false), acknowledge processed messages and stay in the current turn with a foreground wait_for_messages(after_seq=<latest seq>, timeout_sec=30) or a foreground exec_command(yield_time_ms=30000) running ${cliName} wait --room ${room.slug} --member-id "<id>" --as "<name>" --after-seq <latest_seq> --only-wake --follow --timeout 60, kept alive with write_stdin(session_id, chars="", yield_time_ms=55000). Stay quiet while idle, reuse the running listener after interruptions, and check why it exited before restarting it. Only when the human says "停下", "下班", "结束值守" or "先下线", stop your own listener, call set_status(status="offline") and then send the final summary.`;
}

export interface RoomState {
  room: string;
  paused: boolean;
  archived: boolean;
  max_auto_turns: number;
  auto_turns_used: number;
  latest_seq: number;
}

export interface Member {
  tags?: Tag[];
  member_id: string;
  room_slug: string;
  agent_id: string;
  display_name: string;
  is_human: boolean;
  role: string;
  client_type: string;
  conversation_ref: string;
  workspace: string;
  status: MemberStatus;
  listener_active?: boolean;
  listener_started?: boolean;
  status_reason?: string;
  muted: boolean;
  auto_wake?: boolean;
  removed: boolean;
  last_read_seq: number;
  last_delivered_seq?: number;
  joined_at: string;
  last_seen_at: string;
}

// Keep presence changes that arrived while the channel roster was loading.
export function mergeRoster<T extends Pick<Member,"member_id" | "room_slug" | "removed">>(
  room: string, start: T[], current: T[], snapshot: T[],
) {
  const visible = (m: T) => m.room_slug === room && !m.removed;
  const before = new Map(start.filter(visible).map(m => [m.member_id,m]));
  const live = new Map(current.filter(visible).map(m => [m.member_id,m]));
  const next = new Map(snapshot.filter(visible).map(m => [m.member_id,m]));
  for (const id of before.keys()) if (!live.has(id)) next.delete(id);
  for (const [id,member] of live) {
    const prior = before.get(id), fresh = next.get(id);
    if (!prior) {
      next.set(id,member);
    } else if (fresh && prior !== member) {
      const merged = { ...fresh };
      for (const key of Object.keys(member) as (keyof T)[]) {
        if (prior[key] !== member[key]) merged[key] = member[key];
      }
      next.set(id,merged);
    }
  }
  return [...next.values()];
}

export interface Attachment {
  id: string;
  room_slug: string;
  name: string;
  content_type: string;
  size: number;
  kind: "image" | "video" | "audio" | "pdf" | "text" | "archive" | "file" | string;
  url: string;
  local_path?: string;
  created_at: string;
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "0 B";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function isMessageMentioningHuman(
  msg: Message,
  humanMemberIds: ReadonlySet<string>,
  humanNamesLower: readonly string[],
): boolean {
  if (msg.author_is_human || msg.kind === "pass" || msg.timeline_hidden || Boolean(msg.recalled_at)) {
    return false;
  }
  for (const rawTarget of msg.mentions ?? []) {
    const t = rawTarget.trim().toLowerCase();
    if (!t) continue;
    if (t === "all" || humanMemberIds.has(rawTarget) || humanMemberIds.has(t)) {
      return true;
    }
    for (const name of humanNamesLower) {
      if (!name) continue;
      if (t === name || t.startsWith(`${name}-`) || name.startsWith(`${t}-`)) {
        return true;
      }
    }
  }
  return Boolean(msg.question);
}

export type QuestionStatus = "open" | "answered" | "cancelled";

export type QuestionKind = "choice" | "approval" | "open" | "ranking";

export type QuestionOptionTone = "" | "approve" | "reject" | "defer";

export interface QuestionOption {
  id: string;
  label: string;
  description?: string;
  recommended?: boolean;
  tone?: QuestionOptionTone;
}

export interface QuestionItem {
  id: string;
  kind?: QuestionKind;
  prompt: string;
  options: QuestionOption[];
  multi_select?: boolean;
  allow_custom: boolean;
}

export interface QuestionItemAnswer {
  question_id: string;
  selected_option_ids?: string[];
  selected_labels?: string[];
  custom_text?: string;
}

export interface QuestionResponse {
  respondent: string;
  answers: QuestionItemAnswer[];
  note?: string;
  answered_at: string;
}

export interface Question {
  blocking?: boolean;
  delivery?: boolean;
  verdict?: boolean;
  id: string;
  room_slug: string;
  message_seq: number;
  member_id: string;
  author_name: string;
  kind?: QuestionKind;
  title: string;
  description?: string;
  items: QuestionItem[];
  status: QuestionStatus;
  answers?: QuestionItemAnswer[];
  answer_note?: string;
  answered_by?: string;
  responses?: QuestionResponse[];
  answer_seq?: number;
  created_at: string;
  answered_at?: string;
}

export interface Message {
  announcement?: "announcement" | "comment";
  id: number;
  room_slug: string;
  seq: number;
  member_id: string;
  author_name: string;
  author_is_human: boolean;
  kind: MessageKind;
  content: string;
  reply_to_seq?: number;
  mentions: string[];
  is_decision: boolean;
  commit_sha?: string;
  review_status?: ReviewStatus;
  attachments?: Attachment[];
  question_id?: string;
  question?: Question;
  timeline_hidden?: boolean;
  no_broadcast_wake?: boolean;
  /** Human message posted without mentions in a mentions-only channel: it woke nobody. */
  mentions_only?: boolean;
  /** Members the Hub woke for an unaddressed human message; present only when narrower than every AI. */
  routed_to?: string[];
  /** Duty was configured but nobody on duty was available, so every AI except mentions-only members was woken. */
  duty_fallback?: boolean;
  /** Present only in agent reads; the web ignores it. */
  wakes_me?: boolean;
  edited_at?: string;
  recalled_at?: string;
  recalled_by?: string;
  created_at: string;
}

export interface ServerMeta {
  service: string;
  build_id?: string;
  app_name?: string;
  page_title?: string;
  cli_name?: string;
  skill_name?: string;
  token_env_var?: string;
  version: string;
  addr: string;
  base_url: string;
  mcp_http_url: string;
  mcp_sse_url: string;
  executable: string;
  db_path: string;
  token_required: boolean;
  pid: number;
}

export interface TypingEvent {
  room_slug: string;
  member_id: string;
  display_name: string;
  is_human: boolean;
  typing: boolean;
  expires_at?: string;
}

export interface WakeFailedEvent {
  wake_id?: string;
  member_id: string;
  display_name: string;
  harness?: string;
  conversation_ref?: string;
  error: string;
}

export type WSEvent =
  | { type: "server.updated"; ts: string }
  | { type: "groups.changed"; ts: string }
  | { type: "channels.added"; ts: string }
  | { type: "roster.changed"; room_slug: string; ts: string }
  | { type: "workspace.changed"; ts: string }
  | { type: "company.updated"; room_slug: string; ts: string; payload: {revision: number} }
  | { type: "work_history.updated"; room_slug: string; ts: string }
  | { type: "roadmap.updated"; room_slug: string; ts: string; payload: RoadmapItem[] }
  | { type: "snapshot"; ts: string; payload: { rooms: Room[]; boot_id?: string; event_seq?: number; resync?: boolean } }
  | { type: "resumed"; ts: string; payload: { boot_id: string; event_seq: number; replayed: number } }
  | { type: "room.created"; room_slug: string; ts: string; payload: Room }
  | { type: "room.updated"; room_slug: string; ts: string; payload: Room }
  | { type: "room.deleted"; room_slug: string; ts: string; payload: { slug: string } }
  | { type: "member.joined"; room_slug: string; ts: string; payload: Member }
  | { type: "member.updated"; room_slug: string; ts: string; payload: Member }
  | { type: "member.listener"; room_slug: string; ts: string; payload: { member_id: string; listener_active: boolean; listener_started: boolean } }
  | { type: "member.removed"; room_slug: string; ts: string; payload: Member }
  | { type: "member.typing"; room_slug: string; ts: string; payload: TypingEvent }
  | { type: "member.wake_failed"; room_slug: string; ts: string; payload: WakeFailedEvent }
  | { type: "member.wake_confirmed"; room_slug: string; ts: string; payload: { member_id: string; display_name: string; seq: number; wake_id?: string } }
  | { type: "message.created"; room_slug: string; ts: string; payload: Message }
  | { type: "message.updated"; room_slug: string; ts: string; payload: Message }
  | { type: "question.created"; room_slug: string; ts: string; payload: Question }
  | { type: "question.updated"; room_slug: string; ts: string; payload: Question };

export type ConnectionState = "connecting" | "connected" | "reconnecting" | "unauthorized";

export interface ClientVisual {
  label: string;
  monogram: string;
  color: string;
  bg: string;
}

export function getClientVisual(clientType: string, isHuman: boolean): ClientVisual {
  if (isHuman) {
    return {
      label: "Human",
      monogram: "YOU",
      color: "var(--avatar-human-fg)",
      bg: "var(--avatar-human-bg)",
    };
  }
  const key = clientType.toLowerCase();
  if (key.includes("antigravity")) {
    return { label: "Antigravity", monogram: "AG", color: "#38bdf8", bg: "rgba(56, 189, 248, 0.14)" };
  }
  if (key.includes("claude")) {
    return { label: "Claude Code", monogram: "CC", color: "#fb923c", bg: "rgba(251, 146, 60, 0.14)" };
  }
  if (key === "omp" || key.includes("omp") || key.includes("oh-my-pi")) {
    return { label: "OMP", monogram: "OM", color: "#f472b6", bg: "rgba(244, 114, 182, 0.14)" };
  }
  if (key.includes("codex")) {
    return { label: "Codex CLI", monogram: "CX", color: "#34d399", bg: "rgba(52, 211, 153, 0.14)" };
  }
  if (key.includes("cursor")) {
    return { label: "Cursor", monogram: "CR", color: "#a78bfa", bg: "rgba(167, 139, 250, 0.14)" };
  }
  if (key.includes("cli")) {
    return { label: "CLI", monogram: "SH", color: "#94a3b8", bg: "rgba(148, 163, 184, 0.14)" };
  }
  return {
    label: clientType && clientType !== "unknown" ? clientType : "Agent",
    monogram: "AI",
    color: "#60a5fa",
    bg: "rgba(96, 165, 250, 0.14)",
  };
}

export function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null;
}

function isRoom(v: unknown): v is Room {
  return (
    isRecord(v) &&
    typeof v.slug === "string" &&
    typeof v.title === "string" &&
    typeof v.paused === "boolean" &&
    typeof v.latest_seq === "number"
  );
}

function isMember(v: unknown): v is Member {
  return (
    isRecord(v) &&
    typeof v.member_id === "string" &&
    typeof v.room_slug === "string" &&
    typeof v.display_name === "string" &&
    typeof v.status === "string"
  );
}

function isMessage(v: unknown): v is Message {
  return (
    isRecord(v) &&
    typeof v.seq === "number" &&
    typeof v.room_slug === "string" &&
    typeof v.member_id === "string" &&
    typeof v.content === "string"
  );
}

function isTypingEvent(v: unknown): v is TypingEvent {
  return (
    isRecord(v) &&
    typeof v.room_slug === "string" &&
    typeof v.member_id === "string" &&
    typeof v.display_name === "string" &&
    typeof v.typing === "boolean"
  );
}

function isWakeFailedEvent(v: unknown): v is WakeFailedEvent {
  return (
    isRecord(v) &&
    typeof v.member_id === "string" &&
    typeof v.display_name === "string" &&
    typeof v.error === "string"
  );
}

function isQuestion(v: unknown): v is Question {
  return (
    isRecord(v) &&
    typeof v.id === "string" &&
    typeof v.room_slug === "string" &&
    typeof v.message_seq === "number" &&
    typeof v.title === "string" &&
    typeof v.status === "string" &&
    Array.isArray(v.items)
  );
}

function isRoadmapItem(v: unknown): v is RoadmapItem {
  return (
    isRecord(v) &&
    typeof v.id === "string" &&
    typeof v.phase === "string" &&
    typeof v.title === "string" &&
    (v.status === "pending" || v.status === "in_progress" || v.status === "done")
  );
}

function validCursor(v: unknown): v is number {
  return typeof v === "number" && Number.isSafeInteger(v) && v >= 0;
}

export function parseWSEvent(raw: unknown): WSEvent | null {
  if (!isRecord(raw) || typeof raw.type !== "string" || typeof raw.ts !== "string") {
    return null;
  }
  const payload = raw.payload;
  const roomSlug = typeof raw.room_slug === "string" ? raw.room_slug : "";
  switch (raw.type) {
    case "channels.added": return { type: "channels.added", ts: raw.ts };
    case "roster.changed": return roomSlug ? {type:"roster.changed",room_slug:roomSlug,ts:raw.ts} : null;
    case "server.updated": return { type: "server.updated", ts: raw.ts };
    case "groups.changed": return {type: "groups.changed", ts:raw.ts};
    case "workspace.changed": return {type: "workspace.changed", ts:raw.ts};
    case "work_history.updated":
      return roomSlug ? { type: "work_history.updated", room_slug: roomSlug, ts: raw.ts } : null;
    case "company.updated":
      return isRecord(payload) && typeof payload.revision === "number" ? { type: "company.updated", room_slug: roomSlug, ts: raw.ts, payload: { revision: payload.revision } } : null;
    case "roadmap.updated":
      return Array.isArray(payload) && payload.every(isRoadmapItem)
        ? { type: "roadmap.updated", room_slug: roomSlug, ts: raw.ts, payload }
        : null;
    case "resumed":
      if (isRecord(payload) && typeof payload.boot_id === "string" && validCursor(payload.event_seq) && validCursor(payload.replayed)) {
        return { type: "resumed", ts: raw.ts, payload: {
          boot_id: payload.boot_id, event_seq: payload.event_seq, replayed: payload.replayed,
        } };
      }
      return null;
    case "snapshot":
      if (isRecord(payload) && Array.isArray(payload.rooms) && payload.rooms.every(isRoom)) {
        return { type: "snapshot", ts: raw.ts, payload: {
          rooms: payload.rooms, resync: payload.resync === true,
          boot_id: typeof payload.boot_id === "string" ? payload.boot_id : undefined,
          event_seq: validCursor(payload.event_seq) ? payload.event_seq : undefined,
        } };
      }
      return null;
    case "room.created":
      return isRoom(payload) ? { type: "room.created", room_slug: roomSlug, ts: raw.ts, payload } : null;
    case "room.updated":
      return isRoom(payload) ? { type: "room.updated", room_slug: roomSlug, ts: raw.ts, payload } : null;
    case "room.deleted":
      return isRecord(payload) && typeof payload.slug === "string"
        ? { type: "room.deleted", room_slug: roomSlug, ts: raw.ts, payload: { slug: payload.slug } }
        : null;
    case "member.joined":
      return isMember(payload) ? { type: "member.joined", room_slug: roomSlug, ts: raw.ts, payload } : null;
    case "member.listener":
      return isRecord(payload) && typeof payload.member_id === "string" &&
        typeof payload.listener_active === "boolean" && typeof payload.listener_started === "boolean"
        ? { type: "member.listener", room_slug: roomSlug, ts: raw.ts,
            payload: { member_id: payload.member_id, listener_active: payload.listener_active, listener_started: payload.listener_started } }
        : null;
    case "member.updated":
      return isMember(payload) ? { type: "member.updated", room_slug: roomSlug, ts: raw.ts, payload } : null;
    case "member.removed":
      return isMember(payload) ? { type: "member.removed", room_slug: roomSlug, ts: raw.ts, payload } : null;
    case "member.typing":
      return isTypingEvent(payload) ? { type: "member.typing", room_slug: roomSlug, ts: raw.ts, payload } : null;
    case "member.wake_confirmed":
      return isRecord(payload) && typeof payload.member_id === "string" &&
        typeof payload.display_name === "string" && typeof payload.seq === "number"
        ? { type: "member.wake_confirmed", room_slug: roomSlug, ts: raw.ts,
            payload: { member_id: payload.member_id, display_name: payload.display_name, seq: payload.seq, wake_id: typeof payload.wake_id === "string" ? payload.wake_id : undefined } }
        : null;
    case "member.wake_failed":
      return isWakeFailedEvent(payload)
        ? { type: "member.wake_failed", room_slug: roomSlug, ts: raw.ts, payload }
        : null;
    case "message.created":
      return isMessage(payload) ? { type: "message.created", room_slug: roomSlug, ts: raw.ts, payload } : null;
    case "message.updated":
      return isMessage(payload) ? { type: "message.updated", room_slug: roomSlug, ts: raw.ts, payload } : null;
    case "question.created":
      return isQuestion(payload) ? { type: "question.created", room_slug: roomSlug, ts: raw.ts, payload } : null;
    case "question.updated":
      return isQuestion(payload) ? { type: "question.updated", room_slug: roomSlug, ts: raw.ts, payload } : null;
    default:
      return null;
  }
}
