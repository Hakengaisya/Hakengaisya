import type { Goal } from "./components/ProjectGoal";

export interface Brief {
  title: string;
  acceptance: string;
  worker?: string;
  goal_version?: number;
  constraints?: string[];
  depends_on?: string[];
  writes: string[];
  requirements?: { task_type: string; difficulty: string };
}

export interface WorkRecord extends Brief {
  id: string;
  version: number;
  department: string;
  state: string;
  from?: string;
  supersedes?: { id: string; version: number; revision: number };
  superseded_by?: string;
  replacement?: Brief;
  stop_receipt?: { actor: string; revision: number; evidence: string };
  result?: string;
  evidence?: string;
  feedback?: string;
}

export type ComparisonKind = "handoff" | "revision" | "pending";
export type Comparison = { kind: ComparisonKind; previous: WorkRecord; current: WorkRecord; originalVersion: number };

export function taskComparisons(task: WorkRecord, board: readonly WorkRecord[]) {
  const choices: Comparison[] = [];
  if (task.from) {
    const source = board.find(t => t.id === task.from);
    if (source && source.department !== task.department && source.state === "accepted") {
      choices.push({ kind: "handoff", previous: source, current: task, originalVersion: source.version });
    }
  }
  if (task.supersedes) {
    const replaced = board.find(t => t.id === task.supersedes!.id);
    if (replaced && replaced.department === task.department && replaced.state === "cancelled" &&
        replaced.superseded_by === task.id) {
      choices.push({ kind: "revision", previous: replaced, current: task, originalVersion: task.supersedes.version });
    }
  }
  if (task.state === "stopping" && task.replacement) {
    const proposed = { ...task.replacement, id: "", version: 0, department: task.department, state: "proposed" };
    choices.push({ kind: "pending", previous: task, current: proposed, originalVersion: task.version });
  }
  return choices;
}

export function diffValues(left: readonly string[], right: readonly string[], paths = false) {
  const key = (v: string) => paths ? v.replaceAll("\\","/").replace(/\/+$/, "").toLowerCase() : v;
  const a = new Set(left.map(key));
  const b = new Set(right.map(key));
  return {
    left: left.map(value => ({ value, changed: !b.has(key(value)) })),
    right: right.map(value => ({ value, changed: !a.has(key(value)) })),
    changed: a.size !== b.size || [...a].some(v => !b.has(v)),
  };
}

type Fragment = { value: string; changed: boolean };
const words = typeof Intl.Segmenter === "function" ? new Intl.Segmenter("en",{granularity:"word"}) : undefined;

function append(parts: Fragment[], value: string, changed: boolean) {
  const last = parts.at(-1);
  if (last && last.changed === changed) last.value += value;
  else parts.push({value,changed});
}

// Align words in order. Bound the table for older records that exceed today's brief limits.
export function compareWording(before: string, after: string) {
  if (!words || !before || !after || before === after || before.length > 4096 || after.length > 4096) return;
  const a = Array.from(words.segment(before),s => s.segment);
  const b = Array.from(words.segment(after),s => s.segment);
  const width = b.length + 1;
  if ((a.length + 1) * width > 262144) return;
  const scores = new Uint32Array((a.length + 1) * width);
  for (let i = a.length - 1; i >= 0; i--) {
    const weight = a[i]!.trim() ? 4 : 1;
    for (let j = b.length - 1; j >= 0; j--) {
      const k = i * width + j;
      scores[k] = a[i] === b[j] ? scores[k+width+1]! + weight : Math.max(scores[k+width]!,scores[k+1]!);
    }
  }
  const left: Fragment[] = [], right: Fragment[] = [];
  let i = 0, j = 0;
  while (i < a.length || j < b.length) {
    const k = i * width + j;
    if (a[i] === b[j]) {
      append(left,a[i++]!,false);
      append(right,b[j++]!,false);
    } else if (j === b.length || (i < a.length && scores[k+width]! >= scores[k+1]!)) {
      append(left,a[i++]!,true);
    } else {
      append(right,b[j++]!,true);
    }
  }
  return {left,right};
}

type FieldValue = { value: string; changed: boolean; rule?: { position: number; other?: number } };

export type WorkPair = {
  left: FieldValue[]; right: FieldValue[]; changed: boolean;
  label: string; empty: string; paths: boolean; ruleLabel?: string; wording?: ReturnType<typeof compareWording>;
};

// A review identifies a failed rule by its position in the dispatched brief.
function compareRules(left: string[], right: string[], label = "Constraints", ruleLabel = "Constraint"): WorkPair {
  function side(lines: string[], other: string[]): FieldValue[] {
    return lines.map((value,i) => {
      const same = other[i] === value;
      const index = same ? i : other.indexOf(value);
      return {value,changed:!same,rule:{position:i+1,other:index<0 ? undefined : index+1}};
    });
  }
  return {
    label,ruleLabel,empty:"None",paths:false,
    changed:left.length !== right.length || left.some((value,i) => value !== right[i]),
    left:side(left,right),right:side(right,left),
  };
}

export function goalPair(history: readonly Goal[] | undefined, saved?: number, current?: number) {
  if (!history || !saved || !current || !Number.isSafeInteger(saved) || !Number.isSafeInteger(current) ||
    saved < 1 || saved >= current || history.at(-1)?.version !== current) return;
  const exact = (id:number) => {
    const matches = history.filter(goal => goal.version === id);
    const record = matches[0];
    if (matches.length !== 1 || !record || !Number.isSafeInteger(record.revision) || record.revision < 1 ||
        typeof record.objective !== "string" || !record.objective ||
        (record.reason !== undefined && typeof record.reason !== "string") ||
        ![record.constraints,record.criteria,record.decisions].every(list =>
          Array.isArray(list) && list.every(line => typeof line === "string"))) return;
    return record;
  };
  const left = exact(saved);
  const right = exact(current);
  if (left && right && left.revision < right.revision) return {left,right};
  return undefined;
}

function textPair(label:string,left = "",right = "",empty = "None"): WorkPair {
  return {label,empty,paths:false,...diffValues(left ? [left] : [],right ? [right] : []),
    wording:compareWording(left,right)};
}

export function compareGoals(left: Goal, right: Goal): WorkPair[] {
  return [
    textPair("Objective",left.objective,right.objective),
    compareRules(left.constraints,right.constraints,"Hard constraints"),
    compareRules(left.criteria,right.criteria,"Acceptance criteria","Criterion"),
    compareRules(left.decisions,right.decisions,"Approved decisions","Decision"),
    textPair("Reason for change",left.reason,right.reason,"No reason recorded"),
  ];
}

export function compareWork(choice: Comparison, person: (id: string) => string, team: (id: string) => string) {
  const { previous: a, current: b } = choice;
  const rows: WorkPair[] = [];
  const add = (label: string, left: string[], right: string[], empty = "None", paths = false) => {
    rows.push({ label, empty, paths, ...diffValues(left, right, paths) });
  };
  const text = (label: string, left?: string, right?: string, empty?: string) =>
    add(label, left ? [left] : [], right ? [right] : [], empty);
  const prose = (label: string, left = "", right = "", empty = "None") => {
    rows.push(textPair(label,left,right,empty));
  };
  const identity = (label: string, left: string, right: string, resolve: (id: string) => string) => {
    const diff = diffValues(left ? [left] : [], right ? [right] : []);
    for (const v of [...diff.left,...diff.right]) v.value = resolve(v.value);
    rows.push({ ...diff, label, empty: "Unassigned", paths: false });
  };
  identity("Department", a.department, b.department, team);
  identity("Employee", a.worker ?? "", b.worker ?? "", person);
  text("Goal version", "v" + (a.goal_version ?? 1), "v" + (b.goal_version ?? 1));
  prose("Objective", a.title, b.title);
  prose("Acceptance", a.acceptance, b.acceptance);
  const type = (t: WorkRecord) => t.requirements && [t.requirements.task_type, t.requirements.difficulty].join(" · ");
  if (a.requirements || b.requirements) text("Work type", type(a), type(b), "Unknown");
  if (a.depends_on?.length || b.depends_on?.length) add("Inputs", a.depends_on ?? [], b.depends_on ?? []);
  if (a.constraints?.length || b.constraints?.length) rows.push(compareRules(a.constraints ?? [],b.constraints ?? []));
  add("Write scope",a.writes,b.writes,"Read only",true);
  if (a.result || b.result) prose("Delivery", a.result, b.result, "No delivery recorded");
  if (a.evidence || b.evidence) prose("Evidence", a.evidence, b.evidence, "No evidence recorded");
  if (a.feedback || b.feedback) prose("Review feedback", a.feedback, b.feedback);
  return rows;
}
