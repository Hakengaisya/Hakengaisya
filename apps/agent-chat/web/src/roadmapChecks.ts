import type { RoadmapItem } from "./types/domain";

export type DetailPart =
  | { type: "note"; text: string }
  | { type: "check"; text: string; checked: boolean; offset: number; depth: number };

export function parseChecks(details = "") {
  const parts: DetailPart[] = [];
  let block = "";
  let fence = "";
  let closingIndent = 0;
  let offset = 0;
  let done = 0;
  let total = 0;
  const flush = () => {
    if (block.trim()) parts.push({ type: "note", text: block.trimEnd() });
    block = "";
  };
  for (const line of details.split("\n")) {
    const content = line.endsWith("\r") ? line.slice(0, -1) : line;
    const marker = /^([ \t]*)(`{3,}|~{3,})(.*)$/.exec(content);
    if (marker) {
      const indent = marker[1]!.replaceAll("\t", "    ").length;
      const run = marker[2]!;
      if (!fence) {
        fence = run;
        closingIndent = Math.max(3, indent);
      } else if (indent <= closingIndent && run.startsWith(fence) && !marker[3]?.trim()) {
        fence = "";
      }
    }
    const match =
      !marker && !fence && /^([ \t]*)(?:(?:[-+*]|\d+[.)])[ \t]+)?\[([ xX])\][ \t]+(.+)$/.exec(content);
    if (match && match[3]?.trim()) {
      flush();
      const checked = match[2] !== " ";
      parts.push({
        type: "check",
        text: match[3].trim(),
        checked,
        depth: Math.min(4, Math.floor(match[1]!.replaceAll("\t", "  ").length / 2)),
        offset: offset + line.indexOf("[") + 1,
      });
      if (checked) done++;
      total++;
    } else block += line + "\n";
    offset += line.length + 1;
  }
  flush();
  return { parts, done, total };
}

export type DeliveryStep = { title: string; parents: string[]; line: number; repeated: boolean; shortened: boolean };

export function deliverySteps(item: RoadmapItem): DeliveryStep[] {
  const round = item.rework_count ?? 0;
  if (item.status !== "pending" || item.archived_at || item.source || item.message_source ||
      item.delivery_check || item.routes?.some(r => r.round === round) ||
      item.tasks?.some(t => (t.round ?? 0) === round)) return [];
  const details = item.details ?? "";
  const lines = details.split("\n");
  const checks = parseChecks(details).parts.filter(p => p.type === "check").map(p => {
    const line = details.slice(0,p.offset).split("\n").length;
    const depth = Math.floor((/^[ \t]*/.exec(lines[line - 1] ?? "")?.[0] ?? "").replaceAll("\t","  ").length / 2);
    return { ...p, line, depth };
  });
  const parents: typeof checks = [];
  const steps: DeliveryStep[] = [];
  const counts = new Map<string,number>();
  for (const [i,check] of checks.entries()) {
    while (parents.length && parents.at(-1)!.depth >= check.depth) parents.pop();
    if (parents.at(-1)?.checked) check.checked = true;
    if ((checks[i + 1]?.depth ?? 0) > check.depth) {
      parents.push(check);
      continue;
    }
    if (check.checked) continue;
    const title = Array.from(check.text).slice(0,200).join("");
    const path = parents.slice(-3).map(p => Array.from(p.text).slice(0,100).join(""));
    const shortened = title !== check.text || parents.length > 3 || parents.some(p => Array.from(p.text).length > 100);
    counts.set(title.toLowerCase(),(counts.get(title.toLowerCase()) ?? 0) + 1);
    steps.push({ title, parents:path, line:check.line, repeated:false, shortened });
  }
  return steps.map(s => ({...s, repeated:(counts.get(s.title.toLowerCase()) ?? 0) > 1}));
}

export function toggleCheck(details: string, check: Extract<DetailPart, { type: "check" }>) {
  const index = check.offset;
  return details.slice(0, index) + (check.checked ? " " : "x") + details.slice(index + 1);
}

export function currentTasks(item: RoadmapItem) {
  return (item.tasks ?? []).filter(
    (task) => (task.round ?? 0) === (item.rework_count ?? 0) && task.state !== "cancelled",
  );
}

export function itemProgress(item: RoadmapItem) {
  const checks = parseChecks(item.details);
  const linked = currentTasks(item);
  const accepted = linked.filter((task) => task.state === "accepted").length;
  const done = linked.length ? accepted : checks.done;
  const total = linked.length || checks.total;
  return { checks, accepted, linked, done, total, partial: done > 0 && done < total };
}
