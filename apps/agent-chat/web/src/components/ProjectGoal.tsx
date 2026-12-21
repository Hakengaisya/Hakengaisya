import { useState, type ReactNode } from "react";
import { History } from "lucide-react";

export interface Goal {
  version: number;
  objective: string;
  constraints: string[];
  criteria: string[];
  decisions: string[];
  revision: number;
  actor?: string;
  reason?: string;
  affected?: { id: string; version: number; department: string };
}

const sections = [
  ["constraints", "Hard constraints"],
  ["criteria", "Acceptance criteria"],
  ["decisions", "Approved decisions"],
] as const;

export function takeGoal(form: FormData, version: number) {
  const take = (field: string) => {
    const text = String(form.get(field) ?? "").trim();
    form.delete(field);
    return text;
  };
  const lines = (field: string) => take(field).split("\n").map(line => line.trim()).filter(Boolean);
  return {
    version,
    objective: version ? take("projectObjective") : form.get("title"),
    constraints: lines("goal-constraints"),
    criteria: lines("goal-criteria"),
    decisions: lines("goal-decisions"),
    reason: version ? take("goalReason") : undefined,
  };
}

export function GoalFields({ goal, task, impact }: { goal?: Goal; task?: string; impact?: ReactNode }) {
  const [include, setInclude] = useState(false);
  return (
    <div className="goal-fields">
      {task && (
        <label className="goal-include">
          <input type="checkbox" checked={include} onChange={e => setInclude(e.target.checked)} />
          Update the project goal with this task
        </label>
      )}
      {(!task || include) && (
        <>
          {goal && (
            <>
              <label>
                Project goal v{goal.version + 1}
                <textarea className="input" rows={2} name="projectObjective" required maxLength={500} defaultValue={goal.objective} />
              </label>
              <p className="company-note">
                {task
                  ? "This revision redirects " + task + " and applies to new work. All other tasks keep their original briefs."
                  : "Applies to new work. Current tasks keep their original briefs."}
              </p>
              {impact}
            </>
          )}
          <p className="company-note">Enter one item per line. Leads use these details to write task briefs.</p>
          {sections.map(([key, label]) => (
            <label key={key}>
              {label}
              <textarea name={"goal-" + key} className="input" rows={2} maxLength={6011} defaultValue={goal?.[key].join("\n")} />
            </label>
          ))}
          {goal && (
            <label>
              Reason for change
              <input name="goalReason" className="input" required maxLength={500} />
            </label>
          )}
        </>
      )}
    </div>
  );
}

export function GoalHistory({ goals, name, department, edit }: {
  goals: Goal[];
  name: (id: string) => string;
  department: (id: string) => string;
  edit?: () => void;
}) {
  const latest = goals.at(-1);
  if (!latest) return null;
  return (
    <div className="project-goals">
      <details>
        <summary>
          <History size={15} />
          Goal v{latest.version}
          <span>{goals.length > 1 ? "View history" : "View brief"}</span>
        </summary>
        {[...goals].reverse().map((goal) => (
          <article key={goal.version}>
            <small>
              v{goal.version} · {goal.actor ? name(goal.actor) : "Earlier project"} · Board revision {goal.revision}
            </small>
            <strong>{goal.objective}</strong>
            {goal.reason && <p>{goal.reason}</p>}
            {goal.version > 1 && (
              <small>
                {goal.affected
                  ? "Redirected " + department(goal.affected.department) + " · " + goal.affected.id + " v" + goal.affected.version
                  : "For new work only"}
              </small>
            )}
            {sections.map(([key, label]) => goal[key].length > 0 && (
              <div key={key}>
                <b>{label}</b>
                <ul>{goal[key].map(value => <li key={value}>{value}</li>)}</ul>
              </div>
            ))}
          </article>
        ))}
      </details>
      {edit && <button className="btn" onClick={edit}>Change goal</button>}
    </div>
  );
}
