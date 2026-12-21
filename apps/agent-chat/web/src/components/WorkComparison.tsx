import { useState, type ReactNode } from "react";
import type { Goal } from "./ProjectGoal";
import { ArrowRight, Columns2 } from "lucide-react";
import { Dialog } from "./Workspace";
import type { Access } from "../types/domain";
import { ComparisonUsage } from "./ComparisonUsage";
import { compareGoals, goalPair, type WorkPair, compareWork, taskComparisons, type Comparison, type ComparisonKind, type WorkRecord } from "../workComparison";
import "../styles/work-comparison.css";

type Team = { id: string; name: string; lead: string };
type Props = { server: string; self?: Access; job: WorkRecord; jobs: WorkRecord[]; teams: Team[]; name: (id: string) => string; room: string };
const labels = {
  handoff: ["Compare handoff", "Accepted delivery", "Receiving team"],
  revision: ["Compare revision", "Previous task", "Replacement"],
  pending: ["Preview change", "Stopping", "Proposed replacement"],
} as const;

function ComparedFields({rows,before,after,children}: {
  rows: WorkPair[]; before: string; after: string; children?: ReactNode;
}) {
  const [changes, filter] = useState(false);
  const [highlight, setHighlight] = useState(true);
  const changed = rows.filter(row => row.changed);
  return <>
      <div className="wc-tools">
        <span>{changed.length} of {rows.length} fields changed</span>
        <div>
          {changed.some(row => row.wording) && <button type="button" aria-pressed={highlight}
            onClick={() => setHighlight(!highlight)}>Highlight edits</button>}
          <button type="button" aria-pressed={changes} onClick={() => filter(!changes)}>Changes only</button>
        </div>
      </div>
      {children}
      <div className="wc-fields">
        {(changes ? changed : rows).map(row => <section className="wc-block" key={row.label}>
          <h3>{row.label}{row.changed && <span>Changed</span>}</h3>
          <div className="wc-pair">
            {(["left","right"] as const).map(side => <div key={side} className="wc-value" data-side={side}>
              <small>{side === "left" ? before : after}</small>
              {row[side].length ? row[side].map(({ value,changed,rule },i) =>
                <div key={i} data-changed={changed} className={row.paths ? "mono" : ""}>
                  {rule && <span className="wc-rule">{row.ruleLabel} {rule.position}
                    {changed && <span>{rule.other
                      ? (side === "left" ? "Moved to " : "Moved from ") + rule.other
                      : side === "left" ? "Removed" : "Added"}</span>}
                  </span>}
                  {row.paths && changed && <b aria-hidden="true">{side === "left" ? "−" : "+"}</b>}
                  {highlight && row.wording ? row.wording[side].map((part,n) => !part.changed ? part.value :
                    side === "left" ? <del key={n}>{part.value}</del> : <ins key={n}>{part.value}</ins>) : value}
                </div>) : <em>{row.empty}</em>}
            </div>)}
          </div>
        </section>)}
        {changes && !changed.length && <p>No differences in the recorded scope.</p>}
      </div>
  </>;
}

function ComparisonDialog({ choice, teams, name, close, server, room, self }: Pick<Props,"teams" | "name" | "server" | "room" | "self"> & {
  choice: Comparison; close: () => void;
}) {
  const { previous, current, kind, originalVersion } = choice;
  const [title, before, after] = labels[kind];
  const department = (id: string) => teams.find(t => t.id === id);
  const rows = compareWork(choice, name, id => department(id)?.name ?? "Unavailable");
  const summary = (task: WorkRecord, version: number, heading: string) => {
    const team = department(task.department);
    return <div className="wc-side">
      <small>{heading}</small>
      <strong>{task.id ? task.id + " v" + version : "Pending stop confirmation"}</strong>
      <span>{team?.name ?? "Unavailable"}{team?.lead && " · Lead " + name(team.lead)}</span>
      <span>{task.state === "proposed" ? "No write permission yet" : task.state}</span>
    </div>;
  };
  return <Dialog title={title} close={close}>
    <div className="wc-view">
      <div className="wc-pair wc-summary">
        {summary(previous, originalVersion, before)}
        <ArrowRight size={17} aria-hidden="true"/>
        {summary(current, current.version, after)}
      </div>
      <ComparedFields rows={rows} before={before} after={after}>
        <ComparisonUsage server={server} room={room} self={self} earlier={previous.id} current={current.id}/>
      </ComparedFields>
      {kind === "revision" && previous.stop_receipt && <p className="wc-receipt">
        Stop confirmed by {name(previous.stop_receipt.actor)} · Revision {previous.stop_receipt.revision}
        <span>{previous.stop_receipt.evidence}</span>
      </p>}
      <p className="wc-caption">Work records from this channel. Write scope lists declared paths. File contents and runtime output are not inspected.</p>
    </div>
  </Dialog>;
}

export function ComparePlanGoals({history,saved,current,title,context}: {
  history: readonly Goal[]; saved?: number; current?: number; title: string; context: string;
}) {
  const pair = goalPair(history,saved,current);
  if (!pair) return null;
  return <GoalComparison key={JSON.stringify([pair.left.revision,pair.right.revision])}
    pair={pair} title={title} context={context}/>;
}

function GoalComparison({pair,title,context}: {
  pair: {left:Goal;right:Goal}; title:string; context:string;
}) {
  const [open,show] = useState(false);
  const before = "Saved goal v" + pair.left.version;
  const after = "Current goal v" + pair.right.version;
  return <div className="wc-links wc-goal-links">
    <button type="button" onClick={() => show(true)} aria-label={"Compare goals · " + title + " · " + context + " · " + before + " · " + after}>
      <Columns2 size={14} aria-hidden/>Compare goals
    </button>
    {open && <Dialog title="Compare goals" close={() => show(false)}>
      <div className="wc-view">
        <div className="wc-goal-context"><strong>{title}</strong><span>{context}</span></div>
        <div className="wc-pair wc-summary">
          <div className="wc-side"><strong>{before}</strong><small>Board revision {pair.left.revision}</small></div>
          <ArrowRight size={17} aria-hidden/>
          <div className="wc-side"><strong>{after}</strong><small>Board revision {pair.right.revision}</small></div>
        </div>
        <ComparedFields rows={compareGoals(pair.left,pair.right)} before={before} after={after}/>
        <p className="wc-caption">This comparison leaves the plan on v{pair.left.version} and keeps all pauses in place.</p>
      </div>
    </Dialog>}
  </div>;
}

export function WorkComparison({ job, jobs, teams, name, room, server, self }: Props) {
  const [selection, setSelection] = useState<{ kind: ComparisonKind; key: string }>();
  const options = taskComparisons(job,jobs);
  if (!options.length) return null;
  const keyOf = (pair: Comparison) => JSON.stringify([room, pair.kind, pair.previous.id, pair.previous.version, job.id, job.version]);
  const selected = options.find(o => selection?.kind === o.kind && selection.key === keyOf(o));
  return <div className="wc-links">
    {options.map(o => <button type="button" key={o.kind} onClick={() => setSelection({kind:o.kind,key:keyOf(o)})}>
      <Columns2 size={14}/>{labels[o.kind][0]}
    </button>)}
    {selected && <ComparisonDialog choice={selected} server={server} room={room} self={self} teams={teams} name={name} close={() => setSelection(undefined)} />}
  </div>;
}
