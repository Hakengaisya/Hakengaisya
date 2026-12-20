import { useEffect, useState, type FormEvent } from "react";
import {
  ArrowUpRight, BookOpen, Check, ChevronDown, CornerDownRight, FilePenLine,
  Menu, RefreshCw, Search, X,
} from "lucide-react";
import { request } from "../api/client";
import { exactMessageTime } from "../messageTime";
import type { Access, Room, Server } from "../types/domain";
import {
  correctionChanges, correctionPairs, eventLabel, historyMatches, outcomeLabels, scopeLabels,
  type HistoryPage, type WorkNote, type WorkRecord,
} from "../workHistory";
import { compareWording } from "../workComparison";
import { Dialog } from "./Workspace";
import { WorkUsageComparison } from "./WorkUsageComparison";
import "../styles/work-history.css";

const actions = [
  ["all", "Timeline"], ["notes", "Logs"], ["missing", "Missing logs"], ["decisions", "Decisions"], ["rework", "Rework"],
] as const;
const dateLabel = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric", year: "numeric" });
const timeLabel = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" });
const describe = (err: unknown) => err instanceof Error ? err.message : "Unable to load work history.";

type Archive = { field: "member" | "department" | "task"; id: string; label: string };
type Editor = { record: WorkRecord; note?: WorkNote; requestID: string };

function NoteChanges({ previous, note }: { previous: WorkNote; note: WorkNote }) {
  const [expanded, setExpanded] = useState(false);
  const rows = correctionChanges(previous, note);
  return (
    <details className="history-changes" onToggle={e => setExpanded(e.currentTarget.open)}>
      <summary>Compare correction <small>#{previous.id} → #{note.id}</small></summary>
      {expanded && (rows.length ? rows.map(({label, before, after}) => {
        const wording = compareWording(before, after);
        return (
          <div className="history-change" key={label}>
            <strong>{label}</strong>
            {(["left", "right"] as const).map(side => {
              const prior = side === "left";
              const value = prior ? before : after;
              const Mark = prior ? "del" : "ins";
              return (
                <div key={side}>
                  <small>{prior ? "Before" : "After"}</small>
                  <p>{!value ? <em>None</em> : wording ? wording[side].map((part, i) =>
                    part.changed ? <Mark key={i}>{part.value}</Mark> : part.value
                  ) : before && after ? value : <Mark>{value}</Mark>}</p>
                </div>
              );
            })}
          </div>
        );
      }) : <p>No fields changed.</p>)}
    </details>
  );
}

function NoteDialog({ draft, self, close, saved }: {
  draft: Editor;
  self?: Access;
  close: () => void;
  saved: () => void;
}) {
  const { record, note, requestID } = draft;
  const missing = record.missing_note;
  const [scope, setScope] = useState(note?.scope ?? (missing && record.can_write?.includes(missing) ? missing : record.can_write![0]!));
  const [lesson, selectLesson] = useState(note?.trial?.source.note_id ?? 0);
  const options = [...(record.suggestions ?? [])];
  if (note?.trial && !options.some(s => s.note_id === note.trial?.source.note_id)) options.push(note.trial.source);
  const selected = scope === "department" && options.find(s => s.note_id === lesson);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (saving) return;
    const data = new FormData(event.currentTarget);
    setSaving(true);
    try {
      await request<WorkNote>("/api/v1/rooms/" + encodeURIComponent(record.room) + "/work-notes", {
        method: "POST",
        headers: self ? { "X-Hakengaisya-Member": "board" } : { "X-Hakengaisya-Owner": "board" },
        body: JSON.stringify({
          record_id: record.id, scope, supersedes: note?.id, request_id: requestID,
          ...(selected ? { lesson_id: selected.note_id, outcome: data.get("outcome") } : {}),
          finding: data.get("finding"), evidence: data.get("evidence"), next: data.get("next"),
        }),
      });
      saved();
    } catch (err) {
      setError(describe(err));
      setSaving(false);
    }
  };
  return (
    <Dialog title={note ? "Correct an entry" : "Add a work log"} close={() => { if (!saving) close(); }}>
      <form className="ws-fields record-editor" onSubmit={submit}>
        <p>{record.channel} #{record.seq} · {record.task} {record.title}</p>
        <label>Record
          <select value={scope} disabled={!!note || saving} onChange={e => setScope(e.target.value as typeof scope)}>
            {record.can_write?.map(key => <option key={key} value={key}>{scopeLabels[key]}</option>)}
          </select>
        </label>
        <p className="record-help">
          {scope === "employee" ? "Shared with your department lead and the workspace owner."
            : scope === "department" ? "Visible to the department, director and owner. Accepted work can inform later assignments."
            : "Visible to the owner, director and relevant department."}
          {note && " The previous entry stays in history."}
        </p>
        {scope === "department" && options.length > 0 && <>
          <label>Earlier advice checked (optional)
            <select name="lesson" value={lesson} disabled={saving} onChange={e => selectLesson(Number(e.target.value))}>
              <option value={0}>No advice linked</option>
              {options.map(s => <option key={s.note_id} value={s.note_id}>
                {s.task} v{s.version} · Note #{s.note_id}{s.replaced ? " · Superseded" : ""}
              </option>)}
            </select>
          </label>
          {selected && <>
            <div className="record-help">
              <p>{selected.next}</p>
              <p>Source #{selected.seq} · {selected.evidence}</p>
              {selected.replaced && <p>This was the version at submission. It has since been corrected.</p>}
            </div>
            <label>Observed outcome
              <select key={lesson} name="outcome" required disabled={saving}
                defaultValue={note?.trial?.source.note_id === lesson ? note.trial.outcome : ""}>
                <option value="" disabled>Choose the result of the check</option>
                {Object.entries(outcomeLabels).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
              </select>
            </label>
          </>}
        </>}
        <label>What happened?
          <textarea name="finding" rows={3} required maxLength={1200} defaultValue={note?.finding} />
        </label>
        <label>Evidence
          <input name="evidence" required maxLength={500} placeholder="Test result, artifact or message reference" defaultValue={note?.evidence} />
        </label>
        <label>Next time
          <textarea name="next" required rows={2} maxLength={600} defaultValue={note?.next} />
        </label>
        {error && <p role="alert">{error}</p>}
        <footer>
          <button type="button" className="secondary" disabled={saving} onClick={close}>Cancel</button>
          <button type="submit" className="primary" disabled={saving}>{saving ? "Saving…" : note ? "Save correction" : "Save entry"}</button>
        </footer>
      </form>
    </Dialog>
  );
}

export default function WorkHistory({ server, rooms, self, revision, initialProject, openWork, openMessage, nav, close }: {
  initialProject: string;
  server: Server;
  rooms: Room[];
  self?: Access;
  revision: number;
  openWork: (room: string, id?: string) => void;
  openMessage: (room: string, seq: number) => void;
  nav: () => void;
  close: () => void;
}) {
  const [channel, choose] = useState("");
  const [project, setProject] = useState(initialProject);
  const [projects, setProjects] = useState<HistoryPage["projects"]>([]);
  const active = projects?.find(p => p.id === project);
  const [archive, focusArchive] = useState<Archive>();
  const selectArchive = (scope?: Archive, room = channel) => {
    choose(room);
    focusArchive(scope);
    setData(undefined);
    setPages(1);
    expand(undefined);
    find("");
  };
  const [kind, filter] = useState("all");
  const [search, find] = useState("");
  const [refresh, reload] = useState(0);
  const [pages, setPages] = useState(1);
  const [data, setData] = useState<HistoryPage>();
  const [error, setError] = useState("");
  const [draft, edit] = useState<Editor>();
  const [open, expand] = useState<number>();
  const [busy, setBusy] = useState(false);
  const choices = rooms.filter(r => r.server_id === server.id && !r.archived && !r.feed && !["roadmap", "announcement"].includes(r.channel_type));
  const scoped = choices.filter(r => !project || active?.rooms.includes(r.slug));
  const keys = choices.map(r => r.slug).sort().join(",");
  const notesOnly = kind === "notes";
  useEffect(() => {
    const controller = new AbortController();
    setBusy(true);
    setError("");
    const fetchPages = async () => {
      const query = new URLSearchParams({ server_id: server.id, include_projects: "true" });
      if (project) query.set("project",project);
      if (channel) query.set("room", channel);
      if (kind !== "all") query.set("view", kind);
      if (archive) query.set(archive.field, archive.id);
      const result: HistoryPage = { records: [] };
      for (let p = 0; p < pages; p++) {
        const next = await request<HistoryPage>("/api/v1/work-history?" + query, { signal: controller.signal });
        if (controller.signal.aborted) return;
        if (project && p > 0 && next.project_scope !== result.project_scope) {
          throw new Error("Project channels changed while loading. Refresh history.");
        }
        result.project_scope = next.project_scope;
        result.projects = next.projects ?? [];
        result.records.push(...next.records);
        result.next_before = next.next_before;
        if (!next.next_before) break;
        query.set("before", String(next.next_before));
      }
      if (!controller.signal.aborted) {
        setProjects(result.projects);
        const selected = result.projects?.find(p => p.id === project);
        if (project && (!selected || (channel && !selected.rooms.includes(channel)))) {
          edit(undefined);
          selectArchive(undefined, "");
          if (!selected) setProject("");
          return;
        }
        if (draft && project && !selected?.rooms.includes(draft.record.room)) edit(undefined);
        setData(result);
      }
    };
    fetchPages().catch(e => {
      if (!controller.signal.aborted) { setError(describe(e)); setData(undefined); setProjects([]); }
    }).finally(() => { if (!controller.signal.aborted) setBusy(false); });
    return () => controller.abort();
  }, [server.id, project, channel, revision, refresh, pages, kind, keys, archive]);
  const visible = (data?.records ?? []).filter(r => scoped.some(c => c.slug === r.room) &&
    (!channel || r.room === channel) && historyMatches(r, search));
  const begin = (record: WorkRecord, note?: WorkNote) => edit({ record, note, requestID: crypto.randomUUID() });
  return (
    <section className="tasks-desk work-history" aria-label="Work history">
      <header>
        <button className="plain small-only" aria-label="Show servers and channels" onClick={nav}><Menu /></button>
        <div className="task-emblem"><BookOpen size={20} /></div>
        <div className="task-heading"><small>{server.name}</small><h1>Work history</h1></div>
        <button className="plain" aria-label="Refresh work history" disabled={busy} onClick={() => reload(n => n + 1)}><RefreshCw /></button>
        <button className="plain" aria-label="Back to channel" onClick={close}><X /></button>
      </header>
      <div className="task-layout">
        <div className="task-views" role="group" aria-label="History views">
          {actions.map(([id, label]) => <button key={id} aria-pressed={id === kind}
            onClick={() => {if (id !== kind) { setData(undefined); filter(id); setPages(1); expand(undefined); }}}>{label}</button>)}
        </div>
        <div className="task-tools">
          <label><Search size={16} /><input type="search" aria-label="Search loaded history" placeholder="Find a task, employee, team or lesson" value={search} onChange={e => find(e.target.value)} /></label>
          {!!projects?.length && <label>
            <select aria-label="Project view" value={project} onChange={e => {
              setProject(e.target.value); selectArchive(undefined,""); edit(undefined);
            }}>
              <option value="">All projects</option>
              {projects.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
            </select>
          </label>}
          <label><select aria-label="Filter by channel" value={channel} onChange={e => selectArchive(undefined, e.target.value)}>
            <option value="">All project channels</option>
            {scoped.map(r=><option key={r.slug} value={r.slug}>{r.title}</option>)}
          </select></label>
        </div>
        {archive && <div className="history-archive">
          <span>{archive.field === "member" ? "Employee" : archive.field === "department" ? "Department" : "Task"} · {archive.label}</span>
          <button className="plain" aria-label="Clear archive filter" onClick={() => selectArchive()}><X size={15} /></button>
        </div>}
        {error && <p role="alert" className="task-alert">{error}</p>}
        {!busy && data && !visible.length && <div className="task-empty"><BookOpen /><h2>{data.next_before || search ? "No match in loaded history" : "No entries yet"}</h2>
          <p>{notesOnly ? "Open a milestone in Timeline to write a log." : "Work milestones appear here as the team makes progress."}</p></div>}
        {visible.map((r, index) => {
          const date = dateLabel.format(new Date(r.at));
          const previous = visible[index - 1];
          const expanded = open === r.id || (notesOnly && open !== -r.id);
          const activeLogs = (r.notes ?? []).filter(n=>!n.replaced).length;
          const own = self?.seats[r.room] ?? "human_" + r.room;
          const notes = r.notes ?? [];
          const pairs = expanded && correctionPairs(r);
          const scopes: Archive[] = [];
          if (r.worker) scopes.push({ field: "member", id: r.worker, label: r.employee || r.worker });
          if (r.actor && r.actor !== r.worker && !r.actor.startsWith("human_"))
            scopes.push({ field: "member", id: r.actor, label: r.author || r.actor });
          if (r.department) scopes.push({ field: "department", id: r.department, label: r.team || r.department });
          if (r.task) scopes.push({ field: "task", id: r.task, label: r.task });
          return (
            <div key={r.id}>
              {(!previous || date !== dateLabel.format(new Date(previous.at))) && <h2 className="history-date">{date}</h2>}
              <article className="history-row" data-action={r.action}>
                <button className="history-toggle" aria-expanded={expanded} onClick={() => expand(expanded ? -r.id : r.id)}>
                  <time dateTime={r.at} title={exactMessageTime(r.at)}>{timeLabel.format(new Date(r.at))}</time>
                  <span className="history-mark">{r.action === "accept" ? <Check size={14} /> : null}</span>
                  <span className="history-title">
                    <span><b>{eventLabel(r.action)}</b> {r.task && <code>{r.task}{r.version ? " · v" + r.version : ""}</code>} {r.historical && <small>Earlier record</small>}</span>
                    <strong>{r.title || r.channel}</strong>
                    <small>{[r.author, r.employee && r.employee !== r.author ? "For " + r.employee : "", r.team, r.channel, r.goal_version ? "Goal v" + r.goal_version : ""].filter(Boolean).join(" · ")}</small>
                  </span>
                  {r.missing_note ? <span className="history-count history-due">{r.missing_note === "employee" ? "Employee log due" : "Team log due"}</span>
                    : activeLogs > 0 && <span className="history-count">{activeLogs} {activeLogs === 1 ? "log" : "logs"}</span>}
                  <ChevronDown size={16} className="history-chevron" />
                </button>
                {expanded && <div className="history-details">
                  {scopes.length > 0 && <div className="history-archives" role="group" aria-label="Related archives">
                    <span>History</span>
                    {scopes.map(s => <button key={s.field + ":" + s.id} type="button" className="plain"
                      aria-pressed={archive?.field === s.field && archive.id === s.id}
                      onClick={() => selectArchive(archive?.field === s.field && archive.id === s.id ? undefined : s, r.room)}>
                      {s.label}
                    </button>)}
                  </div>}
                  {r.previous && <p>Continues {r.previous}</p>}
                  {r.comparison && <div className="history-comparison">
                    <strong>Returns before acceptance</strong>
                    <button className="plain" onClick={() => openMessage(r.room, r.comparison!.seq)}>
                      {r.comparison.task} · {r.comparison.earlier_returns}
                    </button>
                    <span>→ {r.task} · {r.comparison.current_returns}</span>
                    <small>{r.comparison.lesson_id ? "Linked to note #" + r.comparison.lesson_id + ". " : "Same team, type and difficulty. "}Counts alone do not establish improvement.</small>
                  </div>}
                  {r.comparison && r.task && <WorkUsageComparison
                    server={server.id} self={self} room={r.room} earlier={r.comparison.task} current={r.task}
                  />}
                  {r.attempt && <p>Submission {r.attempt}{r.attempt > 1 && " · Rework"}</p>}
                  {notes.map(n => (
                    <div key={n.id} className="history-note" data-replaced={n.replaced}>
                      <header><strong>{scopeLabels[n.scope]} · {n.author}</strong><small>{n.replaced ? "Superseded" : n.supersedes ? "Correction" : <time dateTime={n.at} title={exactMessageTime(n.at)}>{timeLabel.format(new Date(n.at))}</time>}</small></header>
                      {n.trial && <div className="history-check" data-outcome={n.trial.outcome}>
                        <strong>{outcomeLabels[n.trial.outcome]}</strong>
                        <button className="plain" onClick={() => openMessage(r.room, n.trial!.source.seq)}>
                          {n.trial.source.task} v{n.trial.source.version} · Note #{n.trial.source.note_id}
                        </button>
                        {n.trial.source.replaced && <small>Source later corrected</small>}
                        <p>{n.trial.source.next}</p>
                        <p><span>Source evidence</span> {n.trial.source.evidence}</p>
                      </div>}
                      <p>{n.finding}</p>
                      <p><span>Evidence</span> {n.evidence}</p>
                      <p><span>Next time</span> {n.next}</p>
                      {pairs && pairs.has(n.id) && <NoteChanges previous={pairs.get(n.id)!} note={n} />}
                      {n.actor === own && !n.replaced && r.can_write?.includes(n.scope) && (
                        <button className="plain" onClick={()=>begin(r,n)}>Correct entry</button>
                      )}
                    </div>
                  ))}
                  <div className="history-buttons">
                    {r.can_write?.length ? <button className="secondary" onClick={()=>begin(r)}><FilePenLine size={14} />Add log</button> : null}
                    <button className="plain" onClick={()=>openMessage(r.room,r.seq)}><CornerDownRight size={14} />Source #{r.seq}</button>
                    {r.task && <button className="plain" onClick={()=>openWork(r.room,r.task)}>Open in Work<ArrowUpRight size={14} /></button>}
                  </div>
                </div>}
              </article>
            </div>
          );
        })}
        {busy && <p role="status">Loading work history…</p>}
        {data?.next_before && <button className="secondary history-more" disabled={busy} onClick={()=>setPages(n=>n+1)}>Load earlier activity</button>}
      </div>
      {draft && <NoteDialog draft={draft} self={self} close={()=>edit(undefined)} saved={()=>{
        expand(draft.record.id); edit(undefined); reload(n=>n+1);
      }} />}
    </section>
  );
}
