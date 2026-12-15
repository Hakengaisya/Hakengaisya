import type { RoadmapItem } from "./types/domain";

export type DetailPart =
  | { type: "note"; text: string }
  | { type: "check"; text: string; checked: boolean; offset: number; depth: number };

export function parseChecks(details = "") {
  const parts: DetailPart[] = [];
  let block = "";
  let fence = "";
  let offset = 0;
  let done = 0;
  let total = 0;
  const flush = () => {
    if (block.trim()) parts.push({ type: "note", text: block.trimEnd() });
    block = "";
  };
  for (const line of details.split("\n")) {
    const content = line.endsWith("\r") ? line.slice(0, -1) : line;
    const marker = /^ {0,3}(`{3,}|~{3,})(.*)$/.exec(content);
    if (marker) {
      const run = marker[1]!;
      if (!fence) fence = run;
      else if (run.startsWith(fence) && !marker[2]?.trim()) fence = "";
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
