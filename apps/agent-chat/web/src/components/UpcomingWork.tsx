import { useEffect, useState } from "react";
import { ArrowDownRight, ChevronDown, Clock3, Pause, Play, Radio } from "lucide-react";
import { request } from "../api/client";
import { Dialog } from "./Workspace";
import { blockerTarget, currentPlan, describePlan, ownerPlan, type OwnerPlan, type BlockerTask, type BlockerTarget, type Upcoming } from "../upcomingWork";
import "../styles/upcoming-work.css";

export function UpcomingWork({ room, refresh, name, team, jobs, open, owner }: {
  owner: boolean;
  jobs: readonly BlockerTask[]; open: (target: BlockerTarget) => void;
  room: string; refresh: number; name: (id: string) => string; team: (id: string) => string;
}) {
  const [items, setItems] = useState<Upcoming[]>([]);
  const [collapsed, toggle] = useState(false);
  const [error, fail] = useState(false);
  const [tick, reload] = useState(0);
  const [selected, select] = useState<OwnerPlan>();
  const [saving, save] = useState(false);
  const [message, notify] = useState("");
  const url = "/api/v1/rooms/" + encodeURIComponent(room) + "/upcoming-work";
  const valid = !!selected && owner && currentPlan(items,selected);
  const close = () => { if (!saving) select(undefined); };
  async function changePause() {
    if (!selected || !valid || saving) return;
    save(true);
    notify("");
    try {
      const result = await request<{owner_held:boolean}>(url + "/owner", {
        method:"POST", headers:{"X-Hakengaisya-Owner":"board"},
        body:JSON.stringify({reference:selected.reference, hold:!selected.owner_held}),
      });
      if (result?.owner_held !== !selected.owner_held) throw new Error("Unconfirmed change");
      notify(selected.owner_held ? "Owner pause released." : "Plan paused.");
    } catch {
      notify("Could not confirm this change. Check the latest plan before trying again.");
    } finally {
      select(undefined);
      save(false);
      reload(n => n + 1);
    }
  }
  useEffect(() => {
    if (!message) return;
    const timer = window.setTimeout(() => notify(""), 5000);
    return () => window.clearTimeout(timer);
  },[message]);
  useEffect(() => {
    const update = () => { if (!document.hidden) reload(n => n + 1); };
    const interval = window.setInterval(update, 15000);
    document.addEventListener("visibilitychange", update);
    window.addEventListener("focus", update);
    return () => {
      window.clearInterval(interval);
      document.removeEventListener("visibilitychange", update);
      window.removeEventListener("focus", update);
    };
  },[]);
  useEffect(() => {
    const controller = new AbortController();
    const options = {cache:"no-store" as const, signal:controller.signal};
    const read = () => request<{items: Upcoming[]}>(url, options);
    const load = owner ? request<{items: Upcoming[]}>(url + "/owner", {
      ...options, headers:{"X-Hakengaisya-Owner":"board"},
    }).catch(() => controller.signal.aborted ? {items:[]} : read()) : read();
    load.then(data => {
      if (controller.signal.aborted) return;
      setItems(data.items);
      fail(false);
    }).catch(() => {
      if (controller.signal.aborted) return;
      setItems([]);
      select(undefined);
      fail(true);
    });
    return () => controller.abort();
  },[url,owner,refresh,tick]);
  if (error) return <button className="upcoming-retry" type="button" onClick={() => reload(n => n + 1)}>
    Upcoming work unavailable · Retry
  </button>;
  if (!items.length && !selected) return message ? <p className="company-notice" role="status">{message}</p> : null;
  const actionRows = new Map<string,number>();
  const identity = (item: Upcoming) => JSON.stringify([item.department,item.worker,item.title]);
  for (const item of items) actionRows.set(identity(item),(actionRows.get(identity(item)) ?? 0)+1);
  const ready = items.filter(t => describePlan(t).ready).length;
  return <section className="upcoming-work" aria-label="Upcoming work">
    <button type="button" aria-expanded={!collapsed} onClick={() => toggle(!collapsed)}>
      <Clock3 size={16}/><strong>Upcoming work</strong><small>{ready} ready · {items.length - ready} held</small>
      <ChevronDown size={15} />
    </button>
    {!collapsed && <>
      {items.map((item,i) => {
        const { label, hint, ready } = describePlan(item);
        const target = blockerTarget(room, item, jobs);
        const action = owner && ownerPlan(item) ? item : undefined;
        return <div className="upcoming-row" key={action?.reference ?? i}>
          <div>
            <small>{team(item.department)} · {name(item.worker)}</small>
            <strong>{item.title}</strong>
            {action && <small className="upcoming-origin">{action.source_title} → {action.todo_title}</small>}
            {action && (actionRows.get(identity(item)) ?? 0) > 1 &&
              <small>Reference {action.reference.slice(0,8)}</small>}
            {item.listening && <small className="upcoming-listener"><Radio size={13}/> Listening</small>}
          </div>
          <div>
            <span data-ready={ready}>{label}</span>
            {target && <button type="button" className="upcoming-task" onClick={() => open(target)}>
              Open {target.id}<ArrowDownRight size={13} aria-hidden="true"/>
            </button>}
            <p>{hint}</p>
            {action && <button className="upcoming-pause" type="button" disabled={saving}
              aria-label={`${action.owner_held ? "Release pause" : "Pause plan"} · ${item.title} · ${action.source_title} · ${team(item.department)} · ${name(item.worker)} · ${action.reference.slice(0,8)}`}
              onClick={() => {notify(""); select(action);}}>
              {action.owner_held ? <Play size={13} aria-hidden/> : <Pause size={13} aria-hidden/>}
              {action.owner_held ? "Release pause" : "Pause plan"}
            </button>}
          </div>
        </div>;
      })}
      {message && <p role="status">{message}</p>}
      <p>Prepared briefs only. This view does not assign tasks or start clients.</p>
    </>}
    {selected && <Dialog title={selected.owner_held ? "Release your pause?" : "Pause this plan?"} close={close}>
      <div className="ws-fields upcoming-confirm">
        <div className="upcoming-subject">
          <small>{team(selected.department)} · {name(selected.worker)}</small>
          <strong>{selected.title}</strong>
          <small>{selected.source_title} → {selected.todo_title}</small>
          <small>Reference {selected.reference.slice(0,8)}</small>
        </div>
        {!valid && !saving ? <p role="alert">This plan changed or was dispatched. Check the current list.</p> :
          <p>{!selected.owner_held ? "This plan will wait for you. Other work can still move ahead." :
            selected.lead_held ? "The lead’s pause will stay in place." :
            "The next work check can assign this delivery if all other requirements are met."}</p>}
        <footer>
          <button type="button" className="secondary" onClick={close} disabled={saving}>Back</button>
          <button type="button" className="primary" onClick={() => void changePause()} disabled={saving || !valid}>
            {saving ? "Saving…" : selected.owner_held ? "Release pause" : "Pause plan"}
          </button>
        </footer>
      </div>
    </Dialog>}
  </section>;
}
