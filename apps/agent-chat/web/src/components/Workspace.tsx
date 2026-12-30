import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  AtSign,
  ArrowUpRight,
  BookOpen,
  ChartNoAxesColumn,
  Check,
  ChevronDown,
  ChevronRight,
  CircleCheckBig,
  ClipboardCheck,
  Copy,
  Download,
  Hash,
  Layers3,
  ListChecks,
  ListTodo,
  LockKeyhole,
  Megaphone,
  Menu,
  MessagesSquare,
  Moon,
  Network,
  PanelRight,
  Pause,
  Pencil,
  Play,
  Plus,
  Search,
  Settings,
  Settings2,
  ShieldCheck,
  Sun,
  Bot,
  UserPlus,
  X,
} from "lucide-react";
import { ServerButton } from "./ServerButton";
import { Dismissal } from "./Dismissal";
import { activity, activityLabels, compactCount } from "../serverActivity";
import { AccessGroups, Badges, GroupDetails, GroupPicker, WorkRoles, type GroupEdit } from "./AccessGroups";
import { api, request, setStoredToken } from "../api/client";
import { DEFAULT_TURN_LIMIT } from "../types/domain";
import { dutyGroupName, replyMode, replyModeText, replyModes } from "../replyMode";
import { useBackdropDismiss } from "../hooks/useBackdropDismiss";
import { channelContribution, invitationPreview } from "../workRoles";
import type {
  Access,
  AccessGroup,
  ChannelType,
  ConnectionState,
  Directory,
  Level,
  ReplyMode,
  Room,
  Server,
  ThemeMode,
} from "../types/domain";

const kinds = {
  discussion: { icon: Hash, title: "Discussion", hint: "Coordinate the team and share context." },
  announcement: {
    icon: Megaphone,
    title: "Announcement",
    hint: "Only the owner and leads publish. Comments are optional and stay under each post.",
  },
  work: { icon: ListChecks, title: "Work", hint: "Organize assignments and report progress." },
  review: {
    icon: ClipboardCheck,
    title: "Review",
    hint: "Compare proposals, check evidence and record decisions.",
  },
  management: { icon: Network, title: "Management", hint: "Keep planning and handoffs between leads." },
  roadmap: {
    icon: ListTodo,
    title: "Roadmap",
    hint: "The owner and leads update the checklist. Workers can read it.",
  },
};
export type Panel =
  | "server"
  | "rename"
  | "channel"
  | "settings"
  | "channels"
  | "access"
  | "groups"
  | "invite"
  | "member"
  | "profile";
export type MemberListPosition = { top: number; index: number; id?: string; notice?: string };
export type Present = (panel: Panel, person?: Access, category?: string, list?: MemberListPosition) => void;
type Props = { room: Room; server: Server; rooms: Room[]; directory: Directory; present: Present };
const level = { worker: 1, lead: 2, owner: 3 };
const order = ["Team", "Projects", "Leadership"];
export const ordered = (a: Room, b: Room) => {
  const rank = (g: string) => (order.includes(g) ? order.indexOf(g) : 3);
  return (
    Number(a.archived) - Number(b.archived) ||
    rank(a.category) - rank(b.category) ||
    a.category.localeCompare(b.category) ||
    Number(!a.slug.endsWith("general")) - Number(!b.slug.endsWith("general")) ||
    a.created_at.localeCompare(b.created_at) ||
    a.title.localeCompare(b.title)
  );
};
export function Glyph({ kind, size = 17 }: { kind: ChannelType; size?: number }) {
  const Icon = kinds[kind]?.icon ?? Hash;
  return <Icon size={size} strokeWidth={1.85} />;
}
// Invitations created without a name stay unclaimed until the member joins and names itself.
export const personName = (p: Access) => p.name || "Unclaimed invitation";
export function initials(name: string) {
  const words = name.trim().split(/\s+/);
  return (
    (words[0]?.[0] ?? "") + (words.length > 1 ? (words.at(-1)?.[0] ?? "") : (words[0]?.[1] ?? ""))
  ).toUpperCase();
}
export function Navigation({
  room,
  rooms,
  server,
  directory,
  present,
  select,
  reveal,
  tasks,
  usage,
  history,
  topology,
  models,
  onModels,
  onTopology,
  onHistory,
  onTasks,
  onUsage,
  onAppSettings,
  startAgent,
  theme,
  toggle,
  state,
  nickname,
  close,
}: Props & {
  select: (slug: string) => void;
  reveal: (slug: string) => void;
  tasks: boolean;
  usage: boolean;
  models: boolean;
  onModels?: () => void;
  topology: boolean;
  onTopology: () => void;
  history: boolean;
  onHistory: () => void;
  onTasks: () => void;
  onUsage: () => void;
  onAppSettings: () => void;
  startAgent: () => void;
  theme: ThemeMode;
  toggle: () => void;
  state: ConnectionState;
  nickname: string;
  close: () => void;
}) {
  const [collapsed, setCollapsed] = useState<string[]>([]);
  const [filter, setFilter] = useState("");
  const [open, setOpen] = useState(false);

  useEffect(() => {
    window.sessionStorage.setItem("server_channel_" + server.id, room.slug);
  }, [server.id, room.slug]);
  const owner = !directory.self;
  const group = new Map<string, Room[]>();
  for (const r of rooms.filter((r) => r.server_id === server.id).sort(ordered)) {
    if (![r.title, r.slug, r.category].join(" ").toLowerCase().includes(filter.trim().toLowerCase()))
      continue;
    const g = r.archived ? "Archived" : r.category;
    group.set(g, [...(group.get(g) ?? []), r]);
  }
  const choose = (slug: string) => {
    select(slug);
    setFilter("");
    setOpen(false);
    close();
  };
  return (
    <div className="nav-body">
      <nav className="servers" aria-label="Servers">
        <div className="brand-mark" title="Hakengaisya">
          <img src="/mark.svg" alt="Hakengaisya" width="34" height="34" />
        </div>
        <div className="server-stack">
          {directory.servers.map((s, i) => {
            const channels = rooms.filter((r) => r.server_id === s.id).sort(ordered);
            return (
              <ServerButton key={s.id} server={s} channels={channels} current={server.id === s.id}
                active={room.slug} tone={i % 5} initials={initials(s.name)} choose={choose}
                reveal={(slug) => {
                  setCollapsed((groups) => groups.filter((g) => g !== channels.find((r) => r.slug === slug)?.category));
                  setFilter("");
                  setOpen(false);
                  close();
                  reveal(slug);
                }} />
            );
          })}
          {owner && (
            <button
              className="server-dot add"
              aria-label="Create server"
              title="Create server"
              onClick={() => present("server")}
            >
              <Plus size={20} />
            </button>
          )}
        </div>
        {owner && (
          <button
            type="button"
            className="plain"
            title="App settings"
            aria-label="App settings"
            onClick={() => {
              setOpen(false);
              close();
              onAppSettings();
            }}
          >
            <Settings />
          </button>
        )}
        <button className="plain" title="Switch theme" aria-label="Switch theme" onClick={toggle}>
          {theme === "dark" ? <Sun /> : <Moon />}
        </button>
      </nav>
      <aside className="channel-nav">
        <header>
          <button
            className="server-title"
            title={server.name}
            onClick={() => setOpen(!open)}
            aria-expanded={open}
          >
            <span>{server.name}</span>
            <ChevronDown size={16} />
          </button>
          <button className="plain small-only" aria-label="Close navigation" onClick={close}>
            <X />
          </button>
          {open && (
            <>
              <button className="menu-cover" aria-label="Dismiss menu" onClick={() => setOpen(false)} />
              <div className="server-menu" onClick={() => setOpen(false)}>
                {owner && (
                  <>
                    <button onClick={() => { close(); startAgent(); }}>
                      <Bot />
                      Start agent
                    </button>
                    {onModels && <button aria-current={models ? "page" : undefined}
                      onClick={() => { close(); onModels(); }}>
                      <Layers3 />
                      Model directory
                    </button>}
                    <button onClick={() => present("rename")}>
                      <Pencil />
                      Rename server
                    </button>
                    <button onClick={() => present("channel")}>
                      <Plus />
                      Create channel
                    </button>
                    <button onClick={() => present("channels")}>
                      <Settings2 />
                      Server settings
                    </button>
                    <button onClick={() => present("access")}>
                      <ShieldCheck />
                      Member access
                    </button>
                    <button
                      onClick={() => {
                        close();
                        onAppSettings();
                      }}
                    >
                      <Settings />
                      App settings
                    </button>
                  </>
                )}
                <button onClick={() => present("profile")}>
                  <Settings2 />
                  My profile
                </button>
              </div>
            </>
          )}
        </header>
        <div className="nav-inset">
          <label className="channel-filter">
            <Search size={15} />
            <input
              placeholder="Find a channel"
              aria-label="Find a channel"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
            />
            {filter && (
              <button aria-label="Clear channel search" onClick={() => setFilter("")}>
                <X size={15} />
              </button>
            )}
          </label>
          <button className={"task-link" + (tasks ? " tasks-active" : "")} aria-current={tasks ? "page" : undefined}
            onClick={() => { setFilter(""); close(); onTasks(); }}>
            <ListChecks size={17} />
            Tasks
          </button>
          <button className={"task-link topology-nav" + (topology ? " tasks-active" : "")} aria-current={topology ? "page" : undefined}
            onClick={() => { setFilter(""); close(); onTopology(); }}>
            <Network size={17} />
            Work topology
          </button>
          <button className={"task-link usage-nav" + (usage ? " tasks-active" : "")} aria-current={usage ? "page" : undefined}
            onClick={() => { setFilter(""); close(); onUsage(); }}>
            <ChartNoAxesColumn size={17} />
            Usage
          </button>
          <button className={"task-link history-nav" + (history ? " tasks-active" : "")} aria-current={history ? "page" : undefined}
            onClick={() => { setFilter(""); close(); onHistory(); }}>
            <BookOpen size={17} />
            Work history
          </button>
          {owner && (
            <button className="manage-link" onClick={() => present("access")}>
              <ShieldCheck size={17} />
              Member access
              <span>{directory.people?.filter((p) => p.server_id === server.id).length ?? 0}</span>
            </button>
          )}
        </div>
        <div className="channel-scroll">
          {Array.from(group).map(([g, items]) => {
            const folded = !filter && collapsed.includes(g);
            return (
              <section key={g}>
                <div className="cat">
                  <button
                    aria-expanded={!folded}
                    onClick={() =>
                      setCollapsed(folded ? collapsed.filter((k) => k !== g) : [...collapsed, g])
                    }
                  >
                    {folded ? <ChevronRight size={14} /> : <ChevronDown size={14} />}
                    <span>{g}</span>
                  </button>
                  {owner && g !== "Archived" && (
                    <button
                      aria-label={"Add channel to " + g}
                      title="Create channel"
                      onClick={() => present("channel", undefined, g)}
                    >
                      <Plus size={16} />
                    </button>
                  )}
                </div>
                {!folded &&
                  items.map((r) => (
                    <button
                      key={r.slug}
                      className="channel-link"
                      data-unread={!!activity(r).conversations || undefined}
                      aria-current={!tasks && !usage && !history && !topology && !models && r.slug === room.slug}
                      title={r.title + " · " + kinds[r.channel_type].title}
                      onClick={() => choose(r.slug)}
                    >
                      {!!activity(r).mentions && (
                        <b className="channel-signal" data-activity="mentions"
                          title={activityLabels.mentions + " (" + activity(r).mentions + ")"}>
                          {compactCount(activity(r).mentions)}
                        </b>
                      )}
                      <Glyph kind={r.channel_type} />
                      <span>{r.title}</span>
                      {r.paused && <Pause size={12} />}
                      {r.min_role !== "worker" && <LockKeyhole size={13} />}
                      {(["blockers", "updates", "urgent", "pending"] as const).map((key) =>
                        activity(r)[key] ? (
                          <b className="channel-signal" data-activity={key} key={key}
                            title={activityLabels[key] + " (" + activity(r)[key] + ")"}>{compactCount(activity(r)[key])}</b>
                        ) : null,
                      )}
                    </button>
                  ))}
              </section>
            );
          })}
          {!group.size && <p className="muted">No channels found.</p>}
          {owner && (
            <button className="add-channel" onClick={() => present("channel")}>
              <Plus size={16} />
              New channel
            </button>
          )}
        </div>
        <button className="profile" title="My profile" onClick={() => present("profile")}>
          <span className="face">
            {initials(nickname)}
            <i className={state} />
          </span>
          <span>
            <strong>{nickname}</strong>
            <small>
              {directory.self?.role ?? "Owner"} <span>·</span> {state === "connected" ? "Online" : state}
            </small>
          </span>
          <Settings2 size={17} />
        </button>
      </aside>
    </div>
  );
}
// How human messages without mentions are routed, and which group is on duty in duty mode.
// Only the owner changes them; others see them.
function ReplyModeControl({
  room,
  groups,
  owner,
  save,
  saveDutyGroup,
}: {
  room: Room;
  groups: AccessGroup[];
  owner: boolean;
  save: (mode: ReplyMode) => Promise<void>;
  saveDutyGroup: (group: string) => Promise<void>;
}) {
  const [open, setOpen] = useState(false);
  // The choice shows while saving; once the request settles the channel's value applies again,
  // so a rejected change falls back to the saved value.
  const [saving, setSaving] = useState<ReplyMode>();
  const [savingGroup, setSavingGroup] = useState<string>();
  const mode = saving ?? replyMode(room);
  const dutyGroup = savingGroup ?? room.duty_group ?? "";
  const duty =
    mode === "duty"
      ? dutyGroupName(
          {
            duty_group: dutyGroup,
            duty_group_name: dutyGroup === room.duty_group ? room.duty_group_name : undefined,
          },
          groups,
        )
      : undefined;
  const { label, hint } = replyModeText[mode];
  const title = duty ? hint + "\nDuty group: " + duty : hint;
  const choose = async (next: ReplyMode) => {
    setOpen(false);
    if (next === mode) return;
    setSaving(next);
    await save(next);
    setSaving(undefined);
  };
  const chooseGroup = async (next: string) => {
    setOpen(false);
    if (next === dutyGroup) return;
    setSavingGroup(next);
    await saveDutyGroup(next);
    setSavingGroup(undefined);
  };
  const shown = (
    <>
      {label}
      {duty && <em>{duty}</em>}
    </>
  );
  return (
    <div className="reply-mode">
      <span title={hint}>Unaddressed messages</span>
      {owner ? (
        <button
          className="plain"
          title={title}
          disabled={!!saving || savingGroup !== undefined}
          aria-haspopup="menu"
          aria-expanded={open}
          aria-label={"Unaddressed messages: " + label + (duty ? ", duty group " + duty : "")}
          onClick={() => setOpen(!open)}
        >
          {shown}
          <ChevronDown size={12} />
        </button>
      ) : (
        <b title={title}>{shown}</b>
      )}
      {open && (
        <>
          <button className="menu-cover" aria-label="Dismiss menu" onClick={() => setOpen(false)} />
          <div className="server-menu" role="menu" aria-label="Unaddressed messages">
            {replyModes.map((m) => (
              <button
                key={m}
                role="menuitemradio"
                aria-checked={m === mode}
                onClick={() => void choose(m)}
              >
                <strong>{replyModeText[m].label}</strong>
                <small>{replyModeText[m].hint}</small>
              </button>
            ))}
            {mode === "duty" && (
              <div role="group" aria-label="Duty group" className="duty-groups">
                <p>Duty group</p>
                <button role="menuitemradio" aria-checked={!dutyGroup} onClick={() => void chooseGroup("")}>
                  <strong>None</strong>
                  <small>
                    {groups.length
                      ? "Only priority groups are on duty."
                      : "No access groups on this server yet. Only priority groups are on duty."}
                  </small>
                </button>
                {groups.map((g) => (
                  <button
                    key={g.id}
                    role="menuitemradio"
                    aria-checked={g.id === dutyGroup}
                    onClick={() => void chooseGroup(g.id)}
                  >
                    <strong>{g.name}</strong>
                    <small>
                      {g.access_ids?.length ?? 0} {g.access_ids?.length === 1 ? "member" : "members"}
                    </small>
                  </button>
                ))}
              </div>
            )}
          </div>
        </>
      )}
    </div>
  );
}

export type View = "chat" | "work" | "decisions";
export function Header({
  room,
  server,
  present,
  directory,
  view,
  setView,
  nav,
  people,
  search,
  setSearch,
  replay,
  mentions,
  decisions,
  download,
  pause,
  setReplyMode,
  setDutyGroup,
  startAgent,
}: Props & {
  view: View;
  setView: (v: View) => void;
  nav: () => void;
  people: () => void;
  search: string;
  setSearch: (s: string) => void;
  replay: () => void;
  mentions: number;
  decisions: number;
  download: () => void;
  pause: () => void;
  setReplyMode: (mode: ReplyMode) => Promise<void>;
  setDutyGroup: (group: string) => Promise<void>;
  startAgent: () => void;
}) {
  const [finding, find] = useState(false);
  const announcements = room.channel_type === "announcement" && !room.feed;
  const owner = !directory.self;
  const close = () => {
    find(false);
    setSearch("");
  };
  return (
    <header className="workspace-head">
      <div className="channel-top">
        <button className="plain small-only" aria-label="Show servers and channels" onClick={nav}>
          <Menu />
        </button>
        <div
          className="head-glyph"
          title={kinds[room.channel_type].title}
          aria-label={kinds[room.channel_type].title}
        >
          <Glyph kind={room.channel_type} size={21} />
        </div>
        <div className="head-copy">
          <small>
            {server.name} <ChevronRight size={11} />
            {room.category}
          </small>
          <h1 title={room.topic || room.title}>{room.title}</h1>
        </div>
        {room.min_role !== "worker" && <LockKeyhole size={14} aria-label="Restricted" />}
        {room.archived && <b className="warn">Archived</b>}
        <div className="head-actions">
          {owner && !room.archived && room.channel_type !== "roadmap" && (
            <button
              className="plain pause"
              onClick={pause}
              title={room.paused ? "Resume agents" : "Pause agents"}
              aria-label={room.paused ? "Resume agents" : "Pause agents"}
            >
              {room.paused ? <Play /> : <Pause />}
            </button>
          )}
          {!announcements && room.channel_type !== "roadmap" && <button
            className="plain"
            aria-label="Search messages"
            title="Search messages"
            onClick={() => {
              if (view === "work") setView("chat");
              if (finding || search) close();
              else find(true);
            }}
          >
            <Search />
          </button>}
          {owner && (
            <button
              className="plain"
              title="Channel settings"
              aria-label="Channel settings"
              onClick={() => present("settings")}
            >
              <Settings2 />
            </button>
          )}
          <button className="plain" title="Toggle people" aria-label="Toggle people" onClick={people}>
            <PanelRight />
          </button>
          {owner && !room.feed && room.min_role === "worker" && !announcements && room.channel_type !== "roadmap" && (
            <button className="secondary invite start-agent" onClick={startAgent} aria-label="Start agent" title="Start agent">
              <Bot size={16} />
              <span>Start agent</span>
            </button>
          )}
          {owner && (
            <button className="primary invite" onClick={() => present("invite")} aria-label="Invite member">
              <UserPlus size={16} />
              <span>Invite</span>
            </button>
          )}
        </div>
      </div>
      <div className="workspace-tabs" role="group" aria-label="Channel views" hidden={announcements || room.channel_type === "roadmap"}>
        <button aria-pressed={view === "chat"} onClick={() => setView("chat")}>
          <MessagesSquare />
          Chat
        </button>
        <button
          title={room.feed ? "Open the original Work board" : undefined}
          disabled={!!room.feed && !room.feed.source}
          aria-pressed={view === "work"}
          onClick={() => {
            close();
            setView("work");
          }}
        >
          <Layers3 />
          {room.feed ? "Source work" : "Work"}
        </button>
        <button aria-pressed={view === "decisions"} onClick={() => setView("decisions")}>
          <CircleCheckBig />
          Decisions{decisions > 0 && <span>{decisions}</span>}
        </button>
        <div className="tab-extra">
          {owner && (
            <button
              className="plain"
              title="Review mentions"
              aria-label="Review mentions"
              onClick={() => {
                setView("chat");
                replay();
              }}
            >
              <AtSign />
              {mentions || ""}
            </button>
          )}
          <button className="plain" title="Export Markdown" aria-label="Export Markdown" onClick={download}>
            <Download />
          </button>
          {!room.feed && (
            <ReplyModeControl
              key={room.slug}
              room={room}
              groups={(directory.groups ?? []).filter((g) => g.server_id === room.server_id)}
              owner={owner}
              save={setReplyMode}
              saveDutyGroup={setDutyGroup}
            />
          )}
        </div>
      </div>
      {!announcements && (finding || search) && (
        <label className="find-message">
          <Search size={16} />
          <input
            autoFocus
            placeholder="Search messages or commit SHA"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Escape") close();
            }}
          />
          <button aria-label="Close search" onClick={close}>
            <X size={16} />
          </button>
        </label>
      )}
      {room.paused && (
        <div className="channel-warning">
          Agent replies paused {owner && <button onClick={pause}>Resume</button>}
        </div>
      )}
    </header>
  );
}

export function Dialog({
  title,
  children,
  close,
}: {
  title: string;
  children: ReactNode;
  close: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  // Close on the backdrop only when the press also started there, so dragging a text
  // selection out of a field does not dismiss the dialog.
  const backdrop = useBackdropDismiss(close);
  useEffect(() => {
    const d = ref.current!;
    d.showModal();
    return () => d.close();
  }, []);
  return (
    <dialog
      ref={ref}
      className="ws-dialog"
      aria-label={title}
      onCancel={(e) => {
        e.preventDefault();
        close();
      }}
      {...backdrop}
    >
      <div>
        <header>
          <h2>{title}</h2>
          <button type="button" className="plain" onClick={close} aria-label="Close dialog">
            <X />
          </button>
        </header>
        {children}
      </div>
    </dialog>
  );
}
const actions = {
  server: "Create server",
  rename: "Rename server",
  channel: "Create channel",
  settings: "Channel settings",
  channels: "Server settings",
  access: "Member access",
  groups: "Access groups",
  invite: "Invite member",
  member: "Edit access",
  profile: "My profile",
};
interface RemovalPreview {
  slug: string;
  title: string;
  server: string;
  created_at: string;
  messages: number;
  attachments: number;
  questions: number;
  tasks: number;
  checklist: number;
  feeds: number;
  blocked?: string;
  fingerprint: string;
}

function ChannelMembers({
  people,
  groups,
  selected,
  setSelected,
  busy,
  restricted,
}: {
  people: Access[];
  groups: Directory["groups"];
  selected: string[];
  setSelected: (ids: string[]) => void;
  busy: boolean;
  restricted: boolean;
}) {
  const [query, search] = useState("");
  const term = query.trim().toLowerCase();
  const visible = people.filter((p) => personName(p).toLowerCase().includes(term));
  const all = visible.map((p) => p.id);
  const toggle = (ids: string[]) =>
    setSelected(ids.every((id) => selected.includes(id))
      ? selected.filter((id) => !ids.includes(id))
      : Array.from(new Set([...selected, ...ids])));
  const choice = (label: string, ids: string[], key: string) =>
    ids.length > 0 && (
      <button type="button" key={key} aria-pressed={ids.every((id) => selected.includes(id))}
        disabled={busy} onClick={() => toggle(ids)}>
        {label} · {ids.length}
      </button>
    );
  return (
    <section className="channel-picker create-members" aria-label="Channel members">
      <header>
        <strong>Channel members</strong>
        <span aria-live="polite">{selected.length} selected</span>
      </header>
      {!people.length ? (
        <small>{restricted ? "No team leads on this server." : "No invitations on this server."} Add members later in Member access.</small>
      ) : (
        <>
          <small>
            {restricted ? "Only team leads are eligible. " : ""}
            {selected.length ? "Live delivery needs an active listener or a working wake connection." : "Select who gets access. Leave empty to start alone."}
          </small>
          {people.length > 5 && (
            <input type="search" aria-label="Find a server member" placeholder="Find a member"
              value={query} disabled={busy} onChange={(e)=>search(e.target.value)}
              onKeyDown={(e) => { if (e.key === "Enter") e.preventDefault(); }} />
          )}
          <nav aria-label="Select channel members">
            {choice(term ? "Matches" : "All eligible", all,"all")}
            {!restricted && choice("Leads", visible.filter(p=>p.role==="lead").map(p=>p.id),"lead")}
            {groups?.map((g) => choice(g.name, all.filter(id=>g.access_ids?.includes(id)), "group-"+g.id))}
            {selected.length > 0 && <button type="button" disabled={busy} onClick={()=>setSelected([])}>Clear</button>}
          </nav>
          <div>
            {visible.map((p) => (
              <label key={p.id}>
                <input type="checkbox" checked={selected.includes(p.id)} disabled={busy} onChange={() => toggle([p.id])}/>
                <span>{personName(p)}{!p.name && " · " + p.id.slice(-6)}</span>
                <small>{p.role === "lead" ? "Team lead" : "Worker"}</small>
              </label>
            ))}
            {!visible.length && <p>No matching members.</p>}
          </div>
          {selected.length > 64 && <p role="alert">Select up to 64 members. You can add more later.</p>}
        </>
      )}
    </section>
  );
}

export function Editor({
  panel,
  person,
  category,
  list,
  server,
  room,
  rooms,
  directory,
  present,
  close,
  refresh,
  nickname,
  rename,
  connect,
  reset,
  archive,
  position,
}: Props & {
  panel: Panel;
  person?: Access;
  category?: string;
  list?: MemberListPosition;
  close: () => void;
  refresh: (slug?: string) => Promise<void>;
  nickname: string;
  rename: (name: string) => Promise<void>;
  connect: () => void;
  reset: () => void;
  archive: () => void;
  position?: string;
}) {
  const edit = panel === "settings";
  const self = directory.self;
  const eligible = rooms.filter((r) => r.server_id === server.id && !r.archived && !r.feed).sort(ordered);
  const people = (directory.people ?? []).filter((p) => p.server_id === server.id);
  const groups = (directory.groups ?? []).filter((g) => g.server_id === server.id);
  const [groupEdits, setGroupEdits] = useState<GroupEdit[]>([]);
  const accessList = useRef<HTMLDivElement>(null);
  const drillDown = (next: Panel, selected?: Access, index = -1) => {
    const top = accessList.current?.scrollTop ?? 0;
    present(next, selected, undefined, { top, index, id: selected?.id });
  };
  const showList = (notice?: string) => {
    if (list) present("access", undefined, undefined, { ...list, notice });
    else close();
  };
  useEffect(() => {
    const root = accessList.current;
    if (!list || !root) return;
    const rows = Array.from(root.querySelectorAll("button"));
    const row = rows.find((b) => b.dataset.access === list.id) ?? rows[Math.min(list.index, rows.length - 1)];
    const target = row ?? root.parentElement?.querySelector<HTMLButtonElement>(".group-nav button:last-child");
    root.scrollTop = list.top;
    target?.focus({ preventScroll: true });
    target?.scrollIntoView({ block: "nearest" });
  }, [list]);
  const [kind, setKind] = useState<ChannelType>(edit ? room.channel_type : "work");
  const usesChatBudget = !["roadmap", "announcement"].includes(kind);
  const [floor, setFloor] = useState<Level>(edit ? room.min_role : "worker");
  const [picks, selectMembers] = useState<string[]>([]);
  const candidates = people.filter((p) => level[p.role] >= level[floor]);
  const chosen = candidates.filter((p) => picks.includes(p.id)).map((p) => p.id);
  const changeFloor = (next: Level) => {
    setFloor(next);
    selectMembers(people.filter(p=>level[p.role]>=level[next] && picks.includes(p.id)).map(p=>p.id));
  };
  const [name, setName] = useState(
    panel === "rename"
      ? server.name
      : panel === "profile"
        ? nickname
        : edit
          ? room.title
          : (person?.name ?? ""),
  );
  const [title, setTitle] = useState(position ?? "");
  const [inherit, setInherit] = useState(!edit || !!room.follow_server);
  const defaultLimit = server.max_auto_turns ?? DEFAULT_TURN_LIMIT;
  const dragging = useRef<boolean | null>(null);
  useEffect(() => {
    const stop = () => {
      dragging.current = null;
    };
    window.addEventListener("pointerup", stop);
    return () => window.removeEventListener("pointerup", stop);
  }, []);
  const [slug, setSlug] = useState("");
  const [role, setRole] = useState<Level>(person?.role ?? "worker");
  const [selected, check] = useState<string[]>(
    person?.channels ?? (room.min_role === "worker" && !room.archived ? [room.feed?.source || room.slug] : []),
  );
  const [busy, pending] = useState(false);
  const [error, report] = useState("");
  const [dismissal, setDismissal] = useState(false);
  const [handoff, setHandoff] = useState<{ rooms: string[] }>();
  const [removal, setRemoval] = useState<RemovalPreview>();
  const [confirmation, typeConfirmation] = useState("");
  const [key, issued] = useState("");
  const [copied, copy] = useState("");
  const picked = eligible.filter((r) => selected.includes(r.slug) && level[r.min_role] <= level[role]);
  const linked = rooms.filter(
    (r) =>
      r.feed &&
      !r.archived && r.server_id === server.id && level[r.min_role] <= level[role] &&
      (r.feed.shared ? picked.length > 0 : picked.some((s) => s.slug === r.feed?.source)),
  );
  // Work update channels that belong to one project instead of the pair the server shares.
  const ownFeeds = rooms.filter((r) => r.server_id === server.id && r.feed && !r.feed.shared && !r.archived);
  const hasOwnFeeds = ownFeeds.some((r) => r.feed?.source === room.slug);
  const project = edit && !room.feed && !room.archived && room.channel_type !== "roadmap" && room.channel_type !== "announcement";
  const legacyFeeds = edit && !room.feed && !project && hasOwnFeeds;
  const [folding, confirmFold] = useState(false);
  const visible = [...picked, ...linked];
  const preview = invitationPreview(role,groups,person?.id,groupEdits);
  const contributions = visible.map(r => channelContribution(r,preview));
  const readonly = contributions.filter(value => value === "Read only").length;
  const silent = contributions.filter(value => value === "Chat disabled").length;
  const prefix = server.id === "home" ? "" : server.id + "-";
  const suggested = name
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 48 - prefix.length);
  const invite = panel === "member" || panel === "invite";
  const available = eligible.filter((r) => level[r.min_role] <= level[role]);
  const toggle = (slugs: string[], on: boolean) =>
    check((cur) => (on ? Array.from(new Set([...cur, ...slugs])) : cur.filter((s) => !slugs.includes(s))));
  const dismiss = () => {
    if (!busy) close();
  };
  async function previewRemoval() {
    if (busy || self || !edit) return;
    report("");
    pending(true);
    try {
      const data = await request<RemovalPreview>("/api/v1/rooms/" + encodeURIComponent(room.slug) + "/deletion");
      if (data.slug !== room.slug || data.server !== server.id || Date.parse(data.created_at) !== Date.parse(room.created_at)) {
        throw new Error("The channel changed. Reopen its settings.");
      }
      typeConfirmation("");
      setRemoval(data);
    } catch (e) {
      report(e instanceof Error ? e.message : "Unable to check this channel.");
    } finally { pending(false); }
  }
  async function removeChannel() {
    if (!removal || removal.blocked || busy || self || !edit || removal.slug !== room.slug ||
      removal.server !== server.id || confirmation !== removal.title) return;
    report("");
    pending(true);
    try {
      await api.deleteRoom(removal.slug, removal.fingerprint);
      close();
      await refresh(eligible.find(r => r.slug === prefix + "general")?.slug ?? eligible.find(r => r.slug !== removal.slug)?.slug);
    } catch (e) {
      setRemoval(undefined);
      report(e instanceof Error ? e.message : "Could not delete this channel.");
    } finally { pending(false); }
  }
  async function changeFeeds(change: () => Promise<unknown>) {
    if (busy || self) return;
    report("");
    pending(true);
    try {
      await change();
      confirmFold(false);
      await refresh(room.slug);
    } catch (e) {
      report(e instanceof Error ? e.message : "Could not change the Work update channels.");
    } finally {
      pending(false);
    }
  }
  const foldAll = () =>
    changeFeeds(async () => {
      for (const feed of ownFeeds) await api.updateRoom(feed.slug, { archived: true });
    });
  async function save(data: FormData) {
    if (busy || (invite && preview.stale)) return;
    report("");
    pending(true);
    try {
      let target: string | undefined;
      if (panel === "profile" && self) {
        // A member renames its own seats; the owner keeps control of its permission level.
        await request("/api/v1/rooms/" + encodeURIComponent(room.slug) + "/members/" + self.seats[room.slug], {
          method: "PATCH",
          body: JSON.stringify({ display_name: name.trim(), role: title.trim() }),
        });
      } else if (panel === "profile") {
        await rename(name);
      } else if (panel === "server" || panel === "rename") {
        const s = await request<Server>("/api/v1/servers" + (panel === "rename" ? "/" + server.id : ""), {
          method: panel === "rename" ? "PATCH" : "POST",
          body: JSON.stringify({ name, max_auto_turns: panel === "server" ? Number(data.get("defaultTurns")) : undefined }),
        });
        if (panel === "server") target = s.id + "-general";
      } else if (invite) {
        const result = await request<{ token: string; handoff_rooms?: string[] }>(
          "/api/v1/access" + (person ? "/" + person.id : ""),
          {
            method: person ? "PATCH" : "POST",
            body: JSON.stringify({
                  name, role, server_id: server.id, channels: picked.map((r) => r.slug),
                  group_changes: groupEdits,
                }),
          },
        );
        if (result.token) {
          issued(result.token);
          await refresh();
          return;
        }
        if (person && result.handoff_rooms?.length) {
          setHandoff({ rooms: result.handoff_rooms });
          await refresh();
          return;
        }
      } else {
        const base = {
          title: name.trim(),
          topic: String(data.get("topic") ?? ""),
          workspace: String(data.get("workspace") ?? ""),
          comments_enabled: kind === "announcement" && !(edit && room.feed) ? data.has("comments") : undefined,
          max_auto_turns: inherit || !usesChatBudget ? undefined : Number(data.get("turns")),
        };
        const channel = {
          category: String(data.get("category") ?? "").trim(),
          channel_type: kind,
          min_role: floor,
        };
        if (edit) {
          let needsHandoff = false;
          await api.updateRoom(room.slug, { ...base, channel, follow_server: usesChatBudget && inherit }, rooms => {
            needsHandoff = true;
            setHandoff({rooms});
          });
          if (needsHandoff) {
            await refresh();
            return;
          }
        } else {
          if (picks.length !== chosen.length) {
            selectMembers(chosen);
            throw new Error("The member list changed. Check the selection before creating this channel.");
          }
          const created = await api.createRoom({
            access_ids: chosen.length ? chosen : undefined,
            ...base,
            ...channel,
            slug: prefix + (slug || suggested || "channel-" + crypto.randomUUID().slice(0, 8)),
            server_id: server.id,
          });
          target = created.slug;
        }
      }
      await refresh(target);
      if (panel === "member" && list) showList("Changes saved");
      else close();
    } catch (e) {
      report(e instanceof Error ? e.message : "Unable to save changes.");
    } finally {
      pending(false);
    }
  }
  const copyText = async (value: string, label: string) => {
    try {
      await navigator.clipboard.writeText(value);
      copy(label);
    } catch {
      report("Select the key below and copy it manually.");
    }
  };
  const field = (
    <label>
      {panel === "profile"
        ? "Display name"
        : invite
          ? "Member name"
          : panel === "rename" || panel === "server"
            ? "Server name"
            : "Channel name"}
      <input
        required={!invite}
        maxLength={edit || panel === "channel" ? 120 : 64}
        value={name}
        onChange={(e) => setName(e.target.value)}
        autoFocus
        placeholder={
          invite
            ? "Optional. The member names itself on first join."
            : panel === "server"
              ? "e.g. Product studio"
              : "e.g. Design review"
        }
      />
    </label>
  );
  if (dismissal && !self && (panel === "access" || (person && panel === "member"))) {
    return <Dismissal key={server.id} server={server.id} invitation={person?.id}
      cancel={() => setDismissal(false)} saved={() => {
        setDismissal(false);
        void refresh();
        if (person) showList("Employee dismissed");
        else present("access",undefined,undefined,{top:0,index:0,notice:"Selected seats released"});
      }}/>;
  }
  if (handoff && !self && (edit || (panel === "member" && person))) {
    const done = () => edit ? close() : showList("Changes saved");
    return <Dialog title="Work handoff needed" close={done}>
      <div className="ws-fields">
        <strong>{edit ? "Channel permissions updated" : <>Channel access removed · {person && personName(person)}</>}</strong>
        <p>{edit ? "Some members lost access while holding Work positions. Their conversations stay reserved until their last positions are reassigned or released."
          : "Access ended. The previous conversation stays reserved until its last Work position is reassigned or released."}</p>
        <div className="access-list" aria-label="Channels awaiting handoff">
          {handoff.rooms.map(slug => {
            const channel = rooms.find(r => r.server_id === server.id && r.slug === slug);
            return <p key={slug}>{channel?.title ?? slug} · #{slug}</p>;
          })}
        </div>
        <p>Open Work in each listed channel to review the remaining positions. Check active assignments before replacing a lead or releasing an employee.</p>
        <footer><button className="primary" type="button" onClick={done}>Done</button></footer>
      </div>
    </Dialog>;
  }
  if (removal && !self && edit) {
    return (
      <Dialog title="Delete channel?" close={dismiss}>
        <div className="ws-fields remove-channel">
          <strong>{server.name} / {removal.title}</strong>
          <p>This permanently deletes #{removal.slug} and the following channel data. Archive instead to keep the history.</p>
          <dl>
            <dt>Messages</dt><dd>{removal.messages}</dd>
            <dt>Attachments</dt><dd>{removal.attachments}</dd>
            <dt>Open questions</dt><dd>{removal.questions}</dd>
            <dt>Work tasks</dt><dd>{removal.tasks}</dd>
            <dt>Checklist items</dt><dd>{removal.checklist}</dd>
          </dl>
          {removal.feeds > 0 && <p>Linked Work feeds keep their previous reports and lose their source.</p>}
          {removal.blocked ? <p role="alert">{removal.blocked}</p> : (
            <label>Type “{removal.title}” to confirm
              <input value={confirmation} autoComplete="off" disabled={busy} onChange={e => typeConfirmation(e.target.value)} />
            </label>
          )}
          <footer>
            <button className="secondary" disabled={busy} onClick={() => setRemoval(undefined)}>Cancel</button>
            {!removal.blocked && (
              <button className="danger" disabled={busy || confirmation !== removal.title} onClick={() => void removeChannel()}>
                {busy ? "Deleting…" : "Delete permanently"}
              </button>
            )}
          </footer>
        </div>
      </Dialog>
    );
  }
  return (
    <Dialog title={key ? "Invitation ready" : actions[panel]} close={dismiss}>
      {panel === "channels" ? (
        <ChannelBoard rooms={rooms} server={server} refresh={refresh} close={dismiss} />
      ) : key ? (
        <div className="ws-fields">
          <p>
            <strong>{name.trim() || "The new member"}</strong> has access to {visible.length}{" "}
            {visible.length === 1 ? "channel" : "channels"} in {server.name}. This key is shown once. Share
            it privately.
          </p>
          <label>
            Personal access key
            <input type="password" readOnly value={key} onFocus={(e) => e.target.select()} />
          </label>
          <div className="form-buttons">
            <button className="secondary" onClick={() => void copyText(key, "key")}>
              {copied === "key" ? <Check /> : <Copy />}
              {copied === "key" ? "Key copied" : "Copy key"}
            </button>
            <button
              className="primary"
              onClick={() => void copyText(location.origin + "/#access=" + encodeURIComponent(key), "link")}
            >
              {copied === "link" ? <Check /> : <Copy />}
              {copied === "link" ? "Link copied" : "Copy local link"}
            </button>
          </div>
          <small>
            Open the link on this computer. For an agent, set HAKENGAISYA_TOKEN in its own process and
            connect to {location.origin}/mcp. Use list_rooms to find assigned channels.
          </small>
          {error && <p role="alert">{error}</p>}
          <footer>
            <button className="secondary" disabled={busy} onClick={() => showList("Invitation created")}>
              Done
            </button>
          </footer>
        </div>
      ) : panel === "groups" && !self ? (
        <AccessGroups server={server} groups={groups} people={people} back={() => showList()} refresh={refresh} />
      ) : panel === "access" ? (
        <div className="ws-fields">
          <p>Invitations for {server.name}. Each member has their own key and assigned channels.</p>
          <div className="access-list" ref={accessList}>
            {people.map((p, index) => (
              <button key={p.id} data-access={p.id} onClick={() => drillDown("member", p, index)}>
                <span className="face">{initials(personName(p))}</span>
                <span>
                  <strong>{personName(p)}</strong>
                  <small>
                    {p.role} · {p.channels.length} {p.channels.length === 1 ? "channel" : "channels"}
                  </small>
                  <Badges tags={groups.filter((g) => g.access_ids?.includes(p.id))} />
                  <WorkRoles work={p.work} />
                </span>
                {list?.notice && list.id === p.id ? (
                  <span className="access-saved" role="status"><Check size={14} />Saved</span>
                ) : <Pencil size={15} />}
              </button>
            ))}
            {!people.length && <p>No invitations yet.</p>}
          </div>
          {list?.notice && !people.some((p) => p.id === list.id) && (
            <span role="status" className="access-saved"><Check size={14} />{list.notice}</span>
          )}
          <button type="button" className="secondary" onClick={()=>setDismissal(true)}>Review former seats</button>
          <footer className="group-nav">
            <button className="secondary" onClick={() => drillDown("groups")}>
              <ShieldCheck />
              Access groups
            </button>
            <button className="primary" onClick={() => drillDown("invite")}>
              <UserPlus />
              Invite member
            </button>
          </footer>
        </div>
      ) : (
        <form
          className="ws-fields"
          onSubmit={(e) => {
            e.preventDefault();
            void save(new FormData(e.currentTarget));
          }}
        >
          {field}
          {panel === "profile" && self && (
            <>
              <GroupDetails groups={groups} />
              <WorkRoles work={self.work} />
              <label>
                Position
                <input
                  maxLength={64}
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  placeholder="e.g. Backend reviewer"
                />
              </label>
              <small>
                Access level: {self.role === "lead" ? "Team lead" : "Worker"}. Only the owner can change it.
              </small>
            </>
          )}
          {panel === "profile" && (
            <small className="license-links">
              Hakengaisya © 2026 brkDOTstl and Haku0002 · Includes work by AgentChat Contributors.
              <br />
              You may modify and redistribute this software under{" "}
              <a href="/license.txt" target="_blank" rel="noopener noreferrer">
                GPL-3.0-only
              </a>
              . No warranty.{" "}
              <a href="/notice.txt" target="_blank" rel="noopener noreferrer">
                Copyright notices
              </a>
            </small>
          )}
          {panel === "profile" && (
            <button
              type="button"
              className="secondary"
              onClick={() => {
                setStoredToken("");
                location.reload();
              }}
            >
              Disconnect this tab
            </button>
          )}
          {panel === "server" && (
            <>
              <label>
                Server turn limit
                <input type="number" required min={0} max={1000} name="defaultTurns" defaultValue={DEFAULT_TURN_LIMIT} />
              </label>
              <small>Applies to the five starter channels and future channels. Set 0 for unlimited turns.</small>
              <div className="starter">
                {Object.entries(kinds)
                  .filter(([id]) => id !== "roadmap")
                  .map(([id, c]) => (
                  <div key={id}>
                    <c.icon size={17} />
                    {c.title}
                    <small>
                      {id === "management"
                        ? "Leads only"
                        : id === "announcement"
                          ? "Workers read only"
                          : "By invitation"}
                    </small>
                  </div>
                ))}
              </div>
            </>
          )}
          {(panel === "channel" || edit) && (
            <>
              <label>
                Group
                <input
                  name="category"
                  list="categories"
                  maxLength={48}
                  required
                  defaultValue={category ?? (edit ? room.category : "Projects")}
                />
                <datalist id="categories">
                  {Array.from(new Set([...order, ...eligible.map((r) => r.category)])).map((c) => (
                    <option key={c} value={c} />
                  ))}
                </datalist>
              </label>
              <div className="two-fields">
                <label>
                  Channel type
                  <select
                    disabled={edit && !!room.feed}
                    value={kind}
                    onChange={(e) => {
                      const k = e.target.value as ChannelType;
                      setKind(k);
                      if (k === "management" && floor === "worker") changeFloor("lead");
                    }}
                  >
                    {Object.entries(kinds).map(([id, c]) => (
                      <option key={id} value={id}>
                        {c.title}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  Minimum role
                  <select disabled={edit && !!room.feed} value={floor} onChange={(e) => changeFloor(e.target.value as Level)}>
                    <option value="worker" disabled={kind === "management"}>
                      Worker
                    </option>
                    <option value="lead">Team lead</option>
                    <option value="owner">Owner only</option>
                  </select>
                </label>
              </div>
              <small>
                {kinds[kind].hint}{" "}
                {edit && room.feed?.shared ? "Every invitation on this server reads this channel." :
                  edit && room.feed ? "Manage access in the source channel." :
                  floor === "owner" ? "This channel is private." : edit ? "Other members still need an invitation." : ""}
              </small>
              {kind === "announcement" && !(edit && room.feed) && (
                <label className="turn-follow">
                  <input type="checkbox" name="comments" defaultChecked={edit && !!room.comments_enabled} />
                  Allow channel members to comment on announcements
                </label>
              )}
              {edit && level[floor] > level[room.min_role] && (
                <small role="alert">
                  Saving removes channel access for lower roles. Invite them again to restore access.
                </small>
              )}
              <label>
                Topic
                <input
                  name="topic"
                  maxLength={2000}
                  defaultValue={edit ? room.topic : ""}
                  placeholder="What belongs in this channel?"
                />
              </label>
              {panel === "channel" && !self && floor !== "owner" && (
                <ChannelMembers people={candidates} groups={groups} selected={chosen}
                  setSelected={selectMembers} busy={busy} restricted={floor === "lead"} />
              )}
              {edit && !self && (project || legacyFeeds || !!room.feed) && (
                <section className="channel-picker">
                  <strong>Work updates</strong>
                  {project && (
                    <>
                      <small>
                        {hasOwnFeeds
                          ? "This channel has Progress and Review channels of its own."
                          : "Updates from this channel go to the Progress and Review channels the server shares."}
                      </small>
                      <div className="form-buttons">
                        <button
                          type="button"
                          className="secondary"
                          disabled={busy}
                          onClick={() => void changeFeeds(() => api.setOwnFeeds(room.slug, !hasOwnFeeds))}
                        >
                          {hasOwnFeeds ? "Use the shared channels" : "Give this channel its own"}
                        </button>
                      </div>
                    </>
                  )}
                  {legacyFeeds && (
                    <>
                      <small>Archive only the old Progress and Review channels for {room.title}. Their messages and this channel stay unchanged.</small>
                      <div className="form-buttons">
                        <button type="button" className="secondary" disabled={busy}
                          onClick={() => void changeFeeds(() => api.setOwnFeeds(room.slug, false))}>
                          Archive this channel's old feeds
                        </button>
                      </div>
                    </>
                  )}
                  {!legacyFeeds && ownFeeds.length > 0 && (
                    <>
                      <small>
                        {ownFeeds.length} Work update {ownFeeds.length === 1 ? "channel belongs" : "channels belong"} to
                        single projects on this server. Archiving them sends those updates to the shared pair and keeps
                        their messages.
                      </small>
                      <div className="form-buttons">
                        {folding ? (
                          <>
                            <button type="button" className="danger" disabled={busy} onClick={() => void foldAll()}>
                              Archive {ownFeeds.length} {ownFeeds.length === 1 ? "channel" : "channels"}
                            </button>
                            <button type="button" className="secondary" disabled={busy} onClick={() => confirmFold(false)}>
                              Cancel
                            </button>
                          </>
                        ) : (
                          <button type="button" className="secondary" disabled={busy} onClick={() => confirmFold(true)}>
                            Archive all of them
                          </button>
                        )}
                      </div>
                    </>
                  )}
                </section>
              )}
              <details open={edit && room.max_auto_turns > 0 && room.auto_turns_used >= room.max_auto_turns ? true : undefined}>
                <summary>Agent and routing settings</summary>
                <label>
                  Channel ID
                  <input
                    value={edit ? room.slug : slug}
                    readOnly={edit}
                    pattern={edit ? undefined : "[a-z0-9][a-z0-9\\-]*"}
                    maxLength={48 - prefix.length}
                    placeholder={prefix + (suggested || "Automatic")}
                    onChange={(e) => setSlug(e.target.value)}
                  />
                </label>
                <label>
                  Workspace path
                  <input
                    name="workspace"
                    maxLength={512}
                    defaultValue={edit ? room.workspace : ""}
                    placeholder="Optional project folder"
                  />
                </label>
                {usesChatBudget && <label className="turn-follow">
                  <input type="checkbox" checked={inherit} onChange={(e) => setInherit(e.target.checked)} />
                  Follow server limit ({defaultLimit || "unlimited"})
                </label>}
                {usesChatBudget && !inherit && (
                  <label>
                    Automatic turn limit
                    <input type="number" name="turns" min={0} max={1000}
                      defaultValue={edit && !room.follow_server ? room.max_auto_turns : defaultLimit} required />
                  </label>
                )}
                {edit && (
                  <div className="form-buttons">
                    {usesChatBudget && <button
                      type="button"
                      className="secondary"
                      onClick={() => {
                        reset();
                        close();
                      }}
                    >
                      Reset turns ({room.auto_turns_used})
                    </button>}
                    {room.slug !== "general" && (
                      <button
                        type="button"
                        className="secondary"
                        onClick={() => {
                          archive();
                          close();
                        }}
                      >
                        {room.archived ? "Restore" : "Archive"}
                      </button>
                    )}
                  </div>
                )}
              </details>
              {edit && !self && room.slug !== prefix + "general" && !room.feed?.source && (
                <button type="button" className="danger channel-delete" disabled={busy} onClick={() => void previewRemoval()}>
                  Delete channel
                </button>
              )}
            </>
          )}
          {invite && (
            <>
              <div className="role-choice">
                {(["worker", "lead"] as const).map((v) => (
                  <button
                    type="button"
                    key={v}
                    aria-pressed={role === v}
                    onClick={() => {
                      setRole(v);
                      check(
                        selected.filter((id) =>
                          eligible.some((r) => r.slug === id && level[r.min_role] <= level[v]),
                        ),
                      );
                    }}
                  >
                    {v === "worker" ? <ListChecks /> : <Network />}
                    {v === "worker" ? "Worker" : "Team lead"}
                  </button>
                ))}
              </div>
              <GroupPicker groups={groups} member={person} edits={groupEdits} setEdits={setGroupEdits} />
              <section className="grant-preview" aria-label="Invitation preview" aria-live="polite">
                <strong>After saving · {preview.fromGroups ? "Group roles" : "Role defaults"}</strong>
                <WorkRoles work={preview.work} />
                <small>Chat · {{free:"Free",addressed:"Replies only",queue:"Speaking queue",silent:"Disabled"}[preview.speech]}
                  {" · "}Wake · {{normal:"Channel default",priority:"Priority",mentions:"Mentions only"}[preview.wake]}</small>
                {preview.stale && <small role="alert">A selected group changed. Reopen the invitation to review it.</small>}
              </section>
              <section className="channel-picker">
                <strong>Channel access</strong>
                <small>
                  Drag across rows to select channels. Work feeds are included. Chat restrictions do not change Work roles.
                </small>
                <div className="form-buttons">
                  <button
                    type="button"
                    className="secondary"
                    onClick={() => toggle(available.map((r) => r.slug), picked.length < available.length)}
                  >
                    {picked.length < available.length ? "Select all" : "Clear all"}
                  </button>
                  {Array.from(new Set(available.map((r) => r.category))).map((g) => {
                    const slugs = available.filter((r) => r.category === g).map((r) => r.slug);
                    const all = slugs.every((s) => selected.includes(s));
                    return (
                      <button
                        type="button"
                        key={g}
                        className="secondary"
                        aria-pressed={all}
                        onClick={() => toggle(slugs, !all)}
                      >
                        {g}
                      </button>
                    );
                  })}
                </div>
                <div>
                  {[...eligible]
                    .sort((a, b) => Number(b.slug === room.slug) - Number(a.slug === room.slug))
                    .map((r) => {
                      const locked = level[r.min_role] > level[role];
                      return (
                        <label
                          key={r.slug}
                          onPointerDown={(e) => {
                            if (locked || e.button !== 0) return;
                            e.preventDefault();
                            dragging.current = !selected.includes(r.slug);
                            toggle([r.slug], dragging.current);
                          }}
                          onPointerEnter={() => {
                            if (!locked && dragging.current !== null) toggle([r.slug], dragging.current);
                          }}
                          onClick={(e) => e.preventDefault()}
                        >
                          <input
                            type="checkbox"
                            disabled={locked}
                            checked={!locked && selected.includes(r.slug)}
                            onChange={(e) => toggle([r.slug], e.target.checked)}
                            onKeyDown={(e) => {
                              if (e.key === " ") {
                                e.preventDefault();
                                toggle([r.slug], !selected.includes(r.slug));
                              }
                            }}
                          />
                          <Glyph kind={r.channel_type} />
                          <span>
                            <strong>{r.title}</strong>
                            <small>{r.category}</small>
                          </span>
                          <small>
                            {locked
                              ? r.min_role === "owner"
                                ? "Owner only"
                                : "Lead only"
                              : channelContribution(r,preview)}
                          </small>
                        </label>
                      );
                    })}
                </div>
              </section>
              <div className="preview" aria-live="polite">
                <ShieldCheck size={16} />
                <span>{visible.length} visible · {visible.length - readonly - silent} allow contributions · {readonly} read only
                  {silent > 0 && <> · {silent} chat disabled</>}</span>
              </div>
              {person && (
                <button
                  className="danger"
                  type="button"
                  disabled={busy}
                  onClick={() => setDismissal(true)}
                >
                  Dismiss employee…
                </button>
              )}
              {!person && (
                <details>
                  <summary>Trusted local clients</summary>
                  <p>
                    Only use this for existing owner tools with full access. A room code routes a connection
                    and does not restrict it.
                  </p>
                  <button
                    type="button"
                    className="secondary"
                    onClick={() => {
                      close();
                      connect();
                    }}
                  >
                    Connection settings <ArrowUpRight />
                  </button>
                </details>
              )}
            </>
          )}
          {error && <p role="alert">{error}</p>}
          <footer>
            <button type="button" className="secondary" disabled={busy} onClick={() => showList()}>
              Cancel
            </button>
            <button className="primary" disabled={busy || (!invite && !name.trim()) || (invite && (!picked.length || preview.stale)) || chosen.length > 64}>
              {busy
                ? "Saving…"
                : panel === "invite"
                  ? "Create invitation"
                  : panel === "server" || panel === "channel"
                    ? actions[panel]
                    : "Save changes"}
            </button>
          </footer>
        </form>
      )}
    </Dialog>
  );
}

// One place to review and adjust agent turn limits and pauses for every channel on a server.
function ChannelBoard({
  rooms,
  server,
  refresh,
  close,
}: {
  rooms: Room[];
  server: Server;
  refresh: (slug?: string) => Promise<void>;
  close: () => void;
}) {
  const channels = rooms.filter((r) => r.server_id === server.id && !["roadmap", "announcement"].includes(r.channel_type)).sort(ordered);
  const active = channels.filter((r) => !r.archived);
  const [limit, setLimit] = useState(String(server.max_auto_turns ?? DEFAULT_TURN_LIMIT));
  const [scope, setScope] = useState("all");
  const [notice, setNotice] = useState("");
  useEffect(() => setLimit(String(server.max_auto_turns ?? DEFAULT_TURN_LIMIT)), [server.max_auto_turns]);
  const custom = channels.filter((r) => !r.follow_server).length;
  const count = scope === "all" ? channels.length : scope === "new" ? 0 : channels.length - custom;
  const [busy, pending] = useState(false);
  const [error, report] = useState("");
  async function apply(changes: [string, Parameters<typeof api.updateRoom>[1]][]) {
    if (busy || !changes.length) return;
    setNotice("");
    report("");
    pending(true);
    try {
      for (const [slug, patch] of changes) await api.updateRoom(slug, patch);
      await refresh();
    } catch (e) {
      report(e instanceof Error ? e.message : "Unable to update channels.");
    } finally {
      pending(false);
    }
  }
  const batch = Number(limit);
  const valid = limit.trim() !== "" && Number.isInteger(batch) && batch >= 0 && batch <= 1000;
  async function saveServer() {
    if (!valid || busy) return;
    pending(true);
    report("");
    setNotice("");
    try {
      await request<Server>("/api/v1/servers/" + server.id, {
        method: "PATCH",
        body: JSON.stringify({ max_auto_turns: batch, apply_to: scope }),
      });
      await refresh();
      setNotice("Saved for " + server.name + ". " + (count ? count + " channels updated." : "Existing limits unchanged."));
    } catch (e) {
      report(e instanceof Error ? e.message : "Unable to save server settings.");
    } finally {
      pending(false);
    }
  }
  return (
    <div className="ws-fields channel-board">
      <div className="turn-intro">
        <span className="face">{initials(server.name)}</span>
        <span><strong>{server.name}</strong><small>{channels.length} channels · {custom} custom limits</small></span>
      </div>
      <div className="turn-settings">
        <label>
          Server turn limit
          <input type="number" min={0} max={1000} value={limit} required
            onChange={(e) => { setLimit(e.target.value); setNotice(""); }} />
        </label>
        <label>
          Apply to
          <select value={scope} onChange={(e) => { setScope(e.target.value); setNotice(""); }}>
            <option value="all">All current and future channels</option>
            <option value="following">Keep custom limits</option>
            <option value="new">New channels only</option>
          </select>
        </label>
      </div>
      <small>
        {scope === "all"
          ? "Replaces custom limits, including archived channels. Counters and pauses stay unchanged."
          : scope === "new"
            ? "Existing limits stay fixed. Future channels use this value."
            : "Only channels following the server and future channels use this value."}
        {" "}0 means unlimited.
      </small>
      {!valid && <p role="alert">Enter a whole number from 0 to 1000.</p>}
      <button className="primary" disabled={busy || !valid} onClick={() => void saveServer()}>
        <Check size={16} />
        {scope === "all" ? "Apply to all " + channels.length + " channels" : "Save server limit"}
      </button>
      {notice && <small role="status" className="turn-notice">{notice}</small>}
      {error && <p role="alert">{error}</p>}
      <div className="turn-section">
        <strong>Channel limits</strong>
        <button type="button" className="plain" disabled={busy || !active.some((r) => r.auto_turns_used > 0)}
          onClick={() => void apply(active.filter((r) => r.auto_turns_used > 0).map((r) => [r.slug, { reset_auto_turns: true }]))}>
          Reset all counters
        </button>
      </div>
      <small>Turn limits count consecutive agent replies between human messages.</small>
      <div className="channel-list">
        {channels.map((r) => (
          <div key={r.slug} className="channel-row">
            <Glyph kind={r.channel_type} />
            <span>
              <strong>{r.title}</strong>
              <small>
                {r.follow_server ? "Server" : "Custom"} · {r.auto_turns_used} / {r.max_auto_turns || "∞"} used
                {r.paused ? " · Paused" : ""}
                {r.archived ? " · Archived" : ""}
              </small>
            </span>
            <input
              key={r.max_auto_turns}
              type="number"
              max={1000}
              min={0}
              aria-label={"Turn limit for " + r.title}
              defaultValue={r.max_auto_turns}
              disabled={busy || r.archived}
              onBlur={(e) => {
                const v = Number(e.target.value);
                if (!e.target.value || !Number.isInteger(v) || v < 0 || v > 1000) {
                  e.target.value = String(r.max_auto_turns);
                  report("Enter a whole number from 0 to 1000.");
                } else if (v !== r.max_auto_turns) void apply([[r.slug, { max_auto_turns: v }]]);
              }}
            />
            <button
              type="button"
              className="plain"
              disabled={busy || r.archived || !r.auto_turns_used}
              title="Reset turn counter"
              onClick={() => void apply([[r.slug, { reset_auto_turns: true }]])}
            >
              Reset
            </button>
            <button
              type="button"
              className="plain"
              disabled={busy || r.archived}
              title={r.paused ? "Resume agents" : "Pause agents"}
              aria-label={(r.paused ? "Resume agents in " : "Pause agents in ") + r.title}
              onClick={() => void apply([[r.slug, { paused: !r.paused }]])}
            >
              {r.paused ? <Play size={15} /> : <Pause size={15} />}
            </button>
          </div>
        ))}
      </div>
      <footer>
        <button type="button" className="secondary" onClick={close}>
          Done
        </button>
      </footer>
    </div>
  );
}
