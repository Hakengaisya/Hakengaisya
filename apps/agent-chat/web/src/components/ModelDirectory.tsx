import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { ArrowUpRight, Bot, ChevronDown, Hash, Layers3, Menu, Radio, RefreshCw, Search, ShieldCheck, X } from "lucide-react";
import { request } from "../api/client";
import { clientTitle, connection, handoffRoom, matchModel, removalPreview, restrictions, turnUsage, workload, workSummary, type Inventory, type ModelEntry, type ModelSeat } from "../modelDirectory";
import type { Directory, Room } from "../types/domain";
import { posting } from "../workRoles";
import "../styles/model-directory.css";

const views = { all: "All connections", invitation: "Invitations", local: "Local agents" } as const;
type View = keyof typeof views;

type Navigation = { rooms: Room[]; openWork: (slug:string) => void };

function AccessPreview({entry,rooms,openWork}:Navigation & {entry:ModelEntry}) {
  const [room,select] = useState("");
  const [checking, check] = useState("");
  const [error, fail] = useState("");
  const pending = useRef<AbortController | undefined>(undefined);
  const latest = useRef({entry,rooms,openWork});
  useLayoutEffect(() => { latest.current = {entry,rooms,openWork}; }, [entry,rooms,openWork]);
  const cancel = () => {
    pending.current?.abort();
    pending.current = undefined;
  };
  useLayoutEffect(() => cancel, []);
  const visit = async (target: string) => {
    if (pending.current) return;
    const controller = new AbortController();
    pending.current = controller;
    check(target);
    fail("");
    try {
      const next = await request<Inventory>("/api/v1/model-directory", {cache:"no-store",signal:controller.signal});
      if (controller.signal.aborted) return;
      const current = next.entries.find(e => e.id === entry.id && e.server_id === entry.server_id);
      const seat = current && removalPreview(current,room || undefined)?.review.find(s => s.room === target);
      const visible = latest.current;
      const shown = removalPreview(visible.entry,room || undefined)?.review.find(s => s.room === target);
      if (current && seat && shown && handoffRoom(current,seat,visible.rooms) === target &&
          handoffRoom(visible.entry,shown,visible.rooms) === target) {
        visible.openWork(target);
      } else fail("This handoff changed. Refresh the directory and check the current channel.");
    } catch {
      if (!controller.signal.aborted) fail("Could not verify this handoff. Refresh the directory and try again.");
    } finally {
      if (pending.current === controller) {
        pending.current = undefined;
        check("");
      }
    }
  };
  const channels = entry.seats.filter(s => s.access_kind === "direct");
  const impact = removalPreview(entry,room || undefined);
  const byRoom = new Map(channels.map(s => [s.room,s]));
  const label = (seat:ModelSeat) => {
    const source = seat.source_room && byRoom.get(seat.source_room);
    const relation = seat.access_kind === "shared_feed" ? "Shared feed"
      : source ? "Feed for " + source.channel : "#" + seat.room;
    return <li key={seat.room}>{seat.channel} <small>· {relation}</small></li>;
  };
  return <details className="md-preview" onToggle={e => {
    if (!e.currentTarget.open) { cancel(); check(""); fail(""); }
  }}>
    <summary>Preview access removal</summary>
    <div className="md-scope">
      <label>Preview removing
        <select value={room} onChange={e => { cancel(); check(""); fail(""); select(e.target.value); }}>
          <option value="">Entire invitation</option>
          {channels.length > 1 && channels.map(s =>
            <option key={s.room} value={s.room}>{s.channel} · #{s.room}</option>)}
        </select>
      </label>
      {channels.length === 1 && <small>This is the last direct channel. An invitation needs at least one.</small>}
      {impact ? <>
        <div className="md-impact">
          <section><strong>Would lose access · {impact.lost.length}</strong>
            <ul>{impact.lost.map(label)}</ul>
          </section>
          <section><strong>Would keep access · {impact.retained.length}</strong>
            {impact.retained.length ? <ul>{impact.retained.map(label)}</ul> : <p>No channels on this invitation</p>}
          </section>
        </div>
        {impact.review.length > 0 && <section className="md-handoff">
          <strong>Check handoffs</strong>
          {impact.review.map(s => {
            const target = handoffRoom(entry,s,rooms);
            const roles = s.positions?.map(p => ({director:"Director",lead:"Lead",staff:"Staff"})[p]).join(" / ");
            return <div className="md-handoff-row" key={s.room}>
              <span>{s.channel}<small>{[roles,workSummary(s)].filter(Boolean).join(" · ")}</small></span>
              {target ? <button type="button" disabled={!!checking} onClick={() => void visit(target)}
                aria-label={"Open " + s.channel + " in Work on " + entry.server + " #" + target}>
                {checking === target ? "Checking…" : "Open Work"}<ArrowUpRight size={14}/>
              </button> : <small>Channel unavailable</small>}
            </div>;
          })}
          {error && <p role="alert">{error}</p>}
          <small>Access removal leaves Work responsibilities in place. Plan the handoff in Work.</small>
        </section>}
        <small>Preview only · {entry.server} · No access has changed.</small>
      </> : <p role="status">Access changed or the snapshot is incomplete. Refresh the directory.</p>}
    </div>
  </details>;
}

function Entry({ entry: e, selected, toggle, rooms, openWork }: Navigation & { entry: ModelEntry; selected: boolean; toggle: () => void }) {
  const { clients, models, state } = connection(e);
  const load = workload(e.seats);
  const name = e.name || "Unclaimed invitation";
  const title = models.join(", ") || "Unknown model";
  return <article className="md-entry">
    <button className="md-row" aria-expanded={selected} onClick={toggle}>
      <span className="md-identity">
        <span className="md-icon">{e.kind === "local" ? <Bot size={18}/> : <ShieldCheck size={18}/>}</span>
        <span><strong>{name}</strong><small>{e.kind === "local" ? "Local agent" : e.role === "lead" ? "Lead invitation" : "Worker invitation"}</small></span>
      </span>
      <span className="md-model"><strong>{title}</strong><small>{clients.join(" · ") || "No client"}</small></span>
      <span className="md-server"><strong>{e.server}</strong><small>{e.seats.length} {e.seats.length === 1 ? "channel" : "channels"}</small></span>
      <span><span className="md-status" data-status={state}>{state}</span>
        {load && <small className="md-load">{load}</small>}</span>
      <ChevronDown className="md-chevron" size={16}/>
    </button>
    {selected && <div className="md-details">
      <dl>
        <div><dt>Work roles</dt><dd>{e.kind === "local" ? "Chat only" : e.work.join(" · ") || "None"}</dd></div>
        <div><dt>Groups</dt><dd>{e.groups.join(", ") || "None"}</dd></div>
        <div><dt>Speech</dt><dd>{e.speech}</dd></div>
        <div><dt>Wake rule</dt><dd>{e.wake === "normal" ? "Channel default" : e.wake}</dd></div>
      </dl>
      <div className="md-source">
        <strong>Model evidence</strong>
        <span>{e.kind === "local" && e.seats.some(s => s.model)
          ? "The local launch settings supply the requested model. Runtime identity and provider remain unverified."
          : "Model and provider unknown. A client name or invitation cannot identify the model."}</span>
      </div>
      {e.kind === "invitation" && e.seats.length > 0 &&
        <AccessPreview key={JSON.stringify(e.seats.map(s => [s.room,s.access_kind,s.source_room]))} entry={e} rooms={rooms} openWork={openWork}/>}
      <h3>Channel access</h3>
      {!e.seats.length && <p>No current seats on this server.</p>}
      {e.seats.map(s => <section className="md-seat" key={s.room}>
        <div><strong><Hash size={14}/>{s.channel}</strong><small>{s.channel_type} · {posting(e,s)} · {s.status}</small></div>
        <div><strong>{clientTitle(s.client)}</strong><small>{s.effort ? "Effort · " + s.effort : "Effort unknown"}</small></div>
        <div><strong>{s.listener ? <><Radio size={15}/> Listening</> : "No active listener"}</strong>
          <small>{s.resume_supported ? "Resume supported" : "Resume unavailable"}{s.auto_wake && " · Auto-wake on"}</small></div>
        <div className="md-work">
          {s.work_channel && <strong>{workSummary(s)}</strong>}
          <small>{turnUsage(s)}</small>
        </div>
        {restrictions(e,s).length > 0 && <p>{restrictions(e,s).join(" · ")}</p>}
      </section>)}
    </div>}
  </article>;
}

export default function ModelDirectory({ directory, revision, refresh, nav, close, rooms, openWork }: Navigation & {
  directory: Directory; revision: number; refresh: RefObject<(() => void) | undefined>;
  nav: () => void; close: () => void;
}) {
  const [view, setView] = useState<View>("all");
  const [server, setServer] = useState("");
  const [search, find] = useState("");
  const [open, expand] = useState("");
  const [data, update] = useState<Inventory>();
  const [error, fail] = useState("");
  const [busy, loading] = useState(false);
  const [attempt, reload] = useState(0);
  useEffect(() => {
    let timer: number | undefined;
    const schedule = () => {
      if (timer === undefined) timer = window.setTimeout(() => {
        timer = undefined;
        if (!document.hidden) reload(n => n + 1);
      }, 900);
    };
    refresh.current = schedule;
    const interval = window.setInterval(schedule, 15000);
    document.addEventListener("visibilitychange", schedule);
    window.addEventListener("focus", schedule);
    return () => {
      refresh.current = undefined;
      window.clearTimeout(timer);
      window.clearInterval(interval);
      document.removeEventListener("visibilitychange", schedule);
      window.removeEventListener("focus", schedule);
    };
  },[refresh]);
  useEffect(() => {
    const controller = new AbortController();
    loading(true);
    request<Inventory>("/api/v1/model-directory", { cache: "no-store", signal: controller.signal })
      .then(next => {
        if (controller.signal.aborted) return;
        update(next);
        fail("");
      }).catch(err => {
        if (controller.signal.aborted) return;
        update(undefined);
        fail(err instanceof Error ? err.message : "Could not read the model directory.");
      }).finally(() => { if (!controller.signal.aborted) loading(false); });
    return () => controller.abort();
  }, [attempt, directory, revision]);
  const entries = (data?.entries ?? []).filter(e => (!server || e.server_id === server) && matchModel(e,search));
  const visible = (k: View) => entries.filter(e => k === "all" || e.kind === k);
  const filtered = visible(view);
  return <section className="tasks-desk model-directory" aria-label="Model directory">
    <header>
      <button className="plain small-only" aria-label="Show servers and channels" onClick={nav}><Menu/></button>
      <div className="task-emblem"><Layers3 size={20}/></div>
      <div className="task-heading"><small>Workspace owner</small><h1>Model directory</h1></div>
      {data && <small className="md-time">Updated {new Date(data.observed_at).toLocaleTimeString()}</small>}
      <button className="plain" aria-label="Refresh model directory" onClick={() => reload(n => n + 1)} disabled={busy}><RefreshCw/></button>
      <button className="plain" aria-label="Back to channel" onClick={close}><X/></button>
    </header>
    <div className="task-layout">
      <div className="task-views" role="group" aria-label="Connection type">
        {(Object.keys(views) as View[]).map(k => <button key={k} aria-pressed={k === view} onClick={() => setView(k)}>
          {views[k]}<span>{visible(k).length}</span></button>)}
      </div>
      <div className="task-tools">
        <label><Search size={15}/><input type="search" aria-label="Search model connections" placeholder="Find a model, client, group or channel"
          value={search} onChange={e => find(e.target.value)}/></label>
        <label><select aria-label="Filter models by server" value={server} onChange={e => setServer(e.target.value)}>
          <option value="">All servers</option>
          {directory.servers.map(s => <option key={s.id} value={s.id}>{s.name}</option>)}
        </select></label>
      </div>
      {error && <p role="alert">{error}</p>}
      {!data && busy && <p role="status">Loading connections…</p>}
      {data && (filtered.length ? <>
        <div className="md-head" aria-hidden="true"><span>Connection</span><span>Model & client</span><span>Server</span><span>Presence</span></div>
        {filtered.map(e => <Entry key={e.id} entry={e} rooms={rooms} openWork={openWork} selected={open === e.id} toggle={() => expand(open === e.id ? "" : e.id)}/>)}
        <p className="md-foot">Read only · A connection shows its own server permissions. Model names reflect saved settings where available.</p>
      </> : <div className="task-empty"><Layers3/><h2>{data.entries.length ? "No matching connections" : "No model connections yet"}</h2>
        {data.entries.length > 0 ? <button onClick={() => { find(""); setServer(""); setView("all"); }}>Clear filters</button>
          : <p>Invitations and local agents will appear here.</p>}
      </div>)}
    </div>
  </section>;
}
