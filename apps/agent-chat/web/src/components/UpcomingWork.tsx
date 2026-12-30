import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { ArrowDownRight, ArrowRight, ChevronDown, Clock3, Pause, Play, Radio, Search, UserRoundCog, X } from "lucide-react";
import { request } from "../api/client";
import { Dialog } from "./Workspace";
import { PlanComparison } from "./AssignmentEvidence";
import { ComparePlanGoals } from "./WorkComparison";
import type { Goal } from "./ProjectGoal";
import { blockerTarget, currentPlan, currentTodo, type OwnerTodo, describePlan, earlierPlanGoal, filterPlans, retiredPlans, validPlanMove, type PlanFilter, type PlanMove, type Replacement, type OwnerPlan, type InputJob, type BlockerTarget, type Upcoming } from "../upcomingWork";
import "../styles/upcoming-work.css";

export function UpcomingWork({ room, refresh, name, team, jobs, goals, open, openTodo, owner, revision, candidates, onLoaded }: {
  goals?: Goal[];
  openTodo: (slug:string, item:string, title:string) => boolean;
  onLoaded: () => void;
  revision: number; candidates: (department: string) => Replacement[];
  owner: boolean;
  jobs: readonly InputJob[]; open: (target: BlockerTarget) => void;
  room: string; refresh: number; name: (id: string) => string; team: (id: string) => string;
}) {
  const [result, setItems] = useState<Upcoming[]>();
  const items = result ?? [];
  const loaded = result !== undefined;
  useLayoutEffect(() => { if (loaded) onLoaded(); }, [loaded]);
  const [collapsed, toggle] = useState(false);
  const [query, search] = useState("");
  const [filter, setFilter] = useState<PlanFilter>("All");
  const input = useRef<HTMLInputElement>(null);
  const [error, fail] = useState(false);
  const [tick, reload] = useState(0);
  const [selected, select] = useState<OwnerPlan>();
  const [move, setMove] = useState<PlanMove>();
  const [saving, save] = useState(false);
  const [message, notify] = useState("");
  const [opening, setOpening] = useState("");
  const lookup = useRef<AbortController | null>(null);
  const visit = useRef(openTodo);
  useLayoutEffect(() => { visit.current = openTodo; });
  useLayoutEffect(() => {
    setOpening("");
    return () => {
      lookup.current?.abort();
      lookup.current = null;
    };
  },[room,owner,refresh,revision,selected,collapsed,query,filter,result]);
  const url = "/api/v1/rooms/" + encodeURIComponent(room) + "/upcoming-work";
  const valid = !!selected && owner && currentPlan(items,selected);
  const roster = selected && move ? candidates(selected.department) : [];
  const options = roster.filter(row => row.id !== selected?.worker);
  const canMove = selected && move && validPlanMove(selected,move,revision,options);
  const close = () => { if (!saving) {select(undefined); setMove(undefined);} };
  async function showTodo(plan: OwnerPlan) {
    if (!owner || selected || saving || !currentPlan(items,plan) || plan.reason !== "todo_pending") return;
    lookup.current?.abort();
    const controller = new AbortController();
    lookup.current = controller;
    notify("");
    setOpening(plan.reference);
    try {
      const data = await request<OwnerTodo>(url + "/todo", {
        method:"POST", cache:"no-store", signal:controller.signal,
        headers:{"X-Hakengaisya-Owner":"board"}, body:JSON.stringify({reference:plan.reference,revision}),
      });
      if (controller.signal.aborted || document.querySelector("dialog[open]")) return;
      if (!currentTodo(data,room,plan,revision) || !visit.current(data.room,data.item,plan.todo_title)) {
        throw new Error("Todo unavailable");
      }
    } catch {
      if (!controller.signal.aborted) {
        notify("This Todo is no longer available. Check the current plan.");
        reload(n => n + 1);
      }
    } finally {
      if (lookup.current === controller) {
        lookup.current = null;
        setOpening("");
      }
    }
  }
  async function confirm() {
    if (!selected || !valid || saving || (move && !canMove)) return;
    save(true);
    notify("");
    try {
      const reference = selected.reference;
      const headers = {"X-Hakengaisya-Owner":"board"};
      if (move?.worker) {
        const worker = move.worker.id;
        const result = await request<{worker:string}>(url + "/reassign", {
          method:"POST", headers, body:JSON.stringify({reference,worker,revision:move.revision}),
        });
        if (result?.worker !== worker) throw new Error("Unconfirmed change");
        notify("Planned employee changed to " + move.worker.label + ".");
      } else {
        const result = await request<{owner_held:boolean}>(url + "/owner", {
          method:"POST", headers, body:JSON.stringify({reference,hold:!selected.owner_held}),
        });
        if (result?.owner_held !== !selected.owner_held) throw new Error("Unconfirmed change");
        notify(selected.owner_held ? "Owner pause released." : "Plan paused.");
      }
    } catch {
      notify("Could not confirm this change. Check the latest plan before trying again.");
    } finally {
      select(undefined);
      setMove(undefined);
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
      setMove(undefined);
      fail(true);
    });
    return () => controller.abort();
  },[url,owner,refresh,tick]);
  useEffect(() => {
    if (loaded && !items.length) { search(""); setFilter("All"); }
  },[loaded,items.length]);
  if (!loaded) return <span hidden data-upcoming-loading/>;
  if (error) return <button className="upcoming-retry" type="button" onClick={() => reload(n => n + 1)}>
    Upcoming work unavailable · Retry
  </button>;
  if (!items.length && !selected) return message ? <p className="company-notice" role="status">{message}</p> : null;
  const active = filter !== "All" || !!query;
  const rows = collapsed ? [] : filterPlans(items,filter,query,{
    name,team,owner,target:item => blockerTarget(room,item,jobs),retired:item => retiredPlans(room,item,jobs),
  });
  const reset = () => { search(""); setFilter("All"); input.current?.focus(); };
  const ready = items.filter(t => describePlan(t).ready).length;
  return <section className="upcoming-work" aria-label="Upcoming work">
    <button type="button" aria-expanded={!collapsed} onClick={() => toggle(!collapsed)}>
      <Clock3 size={16}/><strong>Upcoming work</strong><small>{ready} ready · {items.length - ready} held</small>
      <ChevronDown size={15} />
    </button>
    {message && <p role="status">{message}</p>}
    {!collapsed && <>
      {(items.length > 1 || active) && <div className="upcoming-filters">
        <label className="upcoming-search">
          <Search size={15} aria-hidden/>
          <input ref={input} type="search" aria-label="Search upcoming work"
            placeholder="Find a plan, employee or team" value={query}
            onChange={event => search(event.target.value)}
            onKeyDown={event => {
              if (event.key === "Escape" && active && !event.nativeEvent.isComposing) {
                event.stopPropagation();
                event.preventDefault();
                reset();
              }
            }}/>
        </label>
        <div role="group" aria-label="Plan readiness">
          {(["All","Ready","Held"] as const).map(value =>
            <button key={value} type="button" aria-pressed={filter === value} onClick={() => setFilter(value)}>
              {value}
            </button>)}
        </div>
        <small role="status" aria-atomic="true">{rows.length} of {items.length}</small>
        <button type="button" className="upcoming-reset" aria-label="Clear plan filters"
          disabled={!active} onClick={reset} title="Clear plan filters">
          <X size={16} aria-hidden/>
        </button>
      </div>}
      {!rows.length && items.length > 0 && <p className="upcoming-empty">
        No plans match these filters. <button type="button" onClick={reset}>Show all plans</button>
      </p>}
      {rows.map(({item,index,team:department,worker,target,retired,action,reference,goal,label,hint,ready}) => {
        return <div className="upcoming-row" key={action?.reference ?? index}>
          <div>
            <small>{department} · {worker}</small>
            <strong>{item.title}</strong>
            {goal && <small className="upcoming-goal">{goal}</small>}
            {goal && goals && <ComparePlanGoals key={JSON.stringify([room,item.title,item.worker,item.department,item.goal_version,item.current_goal])}
              history={goals} title={item.title} context={[department,worker,reference].filter(Boolean).join(" · ")}
              saved={item.goal_version} current={item.current_goal}/>}
            {action && <small className="upcoming-origin">{action.source_title} → {action.todo_title}</small>}
            {reference && <small>Reference {reference}</small>}
            {item.listening && <small className="upcoming-listener"><Radio size={13}/> Listening</small>}
          </div>
          <div>
            <span data-ready={ready}>{label}</span>
            {target && <button type="button" className="upcoming-task" onClick={() => open(target)}>
              Open {target.id}<ArrowDownRight size={13} aria-hidden="true"/>
            </button>}
            {action && item.reason === "todo_pending" && !action.owner_held && !action.lead_held &&
              <button type="button" className="upcoming-task" disabled={saving || opening === action.reference}
                onClick={() => void showTodo(action)}>
                {opening === action.reference ? "Checking Todo…" : "Open current Todo"}<ArrowDownRight size={13} aria-hidden/>
              </button>}
            {(item.reason !== "input_retired" || !retired.length) && <p>
              {item.reason === "owner_held" && action?.lead_held ? "The lead also paused this plan. Both pauses must be released." : hint}
            </p>}
            {retired.map(input => <div key={input.id} className="upcoming-inputs" role="group" aria-label={"Plan input " + input.id}>
              {input.links.map((link,i) => <span key={link.target.id}>
                {i > 0 && <ArrowRight size={13} aria-hidden/>}
                <button type="button" className="upcoming-task" onClick={() => open(link.target)}>
                  {link.label} {link.target.id}<ArrowDownRight size={13} aria-hidden/>
                </button>
              </span>)}
              <p>{input.hint}</p>
            </div>)}
            {action && <div className="upcoming-actions">
              <button className="upcoming-reassign" type="button" disabled={saving || !!goal}
                title={goal ? "Review the current project goal before changing the employee." : undefined}
                aria-label={`Change employee · ${item.title} · ${action.source_title} · ${name(item.worker)} · ${action.reference.slice(0,8)}`}
                onClick={() => {notify(""); select(action); setMove({revision});}}>
                <UserRoundCog size={14} aria-hidden/>Change employee
              </button>
              <button className="upcoming-pause" type="button" disabled={saving}
                aria-label={`${action.owner_held ? "Release pause" : "Pause plan"} · ${item.title} · ${action.source_title} · ${team(item.department)} · ${name(item.worker)} · ${action.reference.slice(0,8)}`}
                onClick={() => {notify(""); setMove(undefined); select(action);}}>
                {action.owner_held ? <Play size={13} aria-hidden/> : <Pause size={13} aria-hidden/>}
                {action.owner_held ? "Release pause" : "Pause plan"}
              </button>
            </div>}
          </div>
        </div>;
      })}
      <p>Prepared briefs only. This view does not assign tasks or start clients.</p>
    </>}
    {selected && <Dialog title={move ? "Change employee" : selected.owner_held ? "Release your pause?" : "Pause this plan?"} close={close}>
      <div className="ws-fields upcoming-confirm">
        <div className="upcoming-subject">
          <small>{team(selected.department)} · {name(selected.worker)}</small>
          <strong>{selected.title}</strong>
          {earlierPlanGoal(selected) && <small className="upcoming-goal">{earlierPlanGoal(selected)}</small>}
          <small>{selected.source_title} → {selected.todo_title}</small>
          <small>Reference {selected.reference.slice(0,8)}</small>
        </div>
        {(!valid || (move && move.revision !== revision)) && !saving ?
          <p role="alert">This plan or the board changed. Check the current list.</p> : move ? <>
          {valid && revision === move.revision && !saving && roster.some(row => row.id === selected.worker) &&
            <PlanComparison key={JSON.stringify([room,selected.reference,revision,roster])}
              target={{room,reference:selected.reference,revision,department:selected.department,worker:selected.worker}}
              ids={roster.map(row => row.id)} name={name}/>}
          <label>New employee
            <select className="input" value={canMove ? move.worker?.id : ""} disabled={saving}
              onChange={event => setMove({...move,worker:options.find(c=>c.id===event.target.value)})}>
              <option value="">Choose a team member</option>
              {options.map(row => <option key={row.id} value={row.id} disabled={!!row.blocked}>
                {row.label}{row.blocked ? " · " + row.blocked : ""}
              </option>)}
            </select>
          </label>
          {move.worker && !canMove && <p role="alert">The selected employee changed or is no longer available.</p>}
          {!options.some(row=>!row.blocked) && <p>No other employee in this department is available.</p>}
          {canMove && <strong>{name(selected.worker)} → {move.worker?.label}</strong>}
          <p>{selected.owner_held || selected.lead_held ? "This plan will stay paused. " : ""}
            The change keeps the same scope and queue position. It does not start work.</p>
        </> :
          <p>{!selected.owner_held ? "This plan will wait for you. Other work can still move ahead." :
            selected.lead_held ? "The lead’s pause will stay in place." :
            earlierPlanGoal(selected) ? "This removes your pause. The brief still needs review against the current goal." :
            "The next work check can assign this delivery if all other requirements are met."}</p>}
        <footer>
          <button type="button" className="secondary" onClick={close} disabled={saving}>Back</button>
          <button type="button" className="primary" onClick={() => void confirm()} disabled={saving || !valid || (!!move && !canMove)}>
            {saving ? "Saving…" : move ? "Confirm change" : selected.owner_held ? "Release pause" : "Pause plan"}
          </button>
        </footer>
      </div>
    </Dialog>}
  </section>;
}
