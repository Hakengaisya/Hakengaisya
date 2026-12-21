import { useEffect, useState } from "react";
import { ArrowDownRight, ChevronDown, Clock3, Radio } from "lucide-react";
import { request } from "../api/client";
import { blockerTarget, describePlan, type BlockerTask, type BlockerTarget, type Upcoming } from "../upcomingWork";
import "../styles/upcoming-work.css";

export function UpcomingWork({ room, refresh, name, team, jobs, open }: {
  jobs: readonly BlockerTask[]; open: (target: BlockerTarget) => void;
  room: string; refresh: number; name: (id: string) => string; team: (id: string) => string;
}) {
  const [items, setItems] = useState<Upcoming[]>([]);
  const [collapsed, toggle] = useState(false);
  const [error, fail] = useState(false);
  const [tick, reload] = useState(0);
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
    request<{items: Upcoming[]}>("/api/v1/rooms/" + encodeURIComponent(room) + "/upcoming-work", {
      cache: "no-store", signal: controller.signal,
    }).then(data => {
      if (controller.signal.aborted) return;
      setItems(data.items);
      fail(false);
    }).catch(() => {
      if (controller.signal.aborted) return;
      setItems([]);
      fail(true);
    });
    return () => controller.abort();
  },[room,refresh,tick]);
  if (error) return <button className="upcoming-retry" type="button" onClick={() => reload(n => n + 1)}>
    Upcoming work unavailable · Retry
  </button>;
  if (!items.length) return null;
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
        return <div className="upcoming-row" key={i}>
          <div>
            <small>{team(item.department)} · {name(item.worker)}</small>
            <strong>{item.title}</strong>
            {item.listening && <small className="upcoming-listener"><Radio size={13}/> Listening</small>}
          </div>
          <div>
            <span data-ready={ready}>{label}</span>
            {target && <button type="button" className="upcoming-task" onClick={() => open(target)}>
              Open {target.id}<ArrowDownRight size={13} aria-hidden="true"/>
            </button>}
            <p>{hint}</p>
          </div>
        </div>;
      })}
      <p>Prepared briefs only. This view does not assign tasks or start clients.</p>
    </>}
  </section>;
}
