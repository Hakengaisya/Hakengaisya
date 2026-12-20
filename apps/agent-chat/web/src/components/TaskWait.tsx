import { useEffect, useState } from "react";
import { CircleAlert, Clock3 } from "lucide-react";
import { request } from "../api/client";
import { waitDescription, type ListedJob, type SeatNames, type WaitReason } from "../taskWait";
import type { PendingDecision } from "../decisions";
import type { TaskQuestion } from "../taskQuestions";
import "../styles/task-wait.css";

// One request at a time. Wake completion and idle transitions can occur without a board revision.
export function useTaskList<T extends ListedJob>(server: string, scope: string, version: string, live: boolean, includeDecisions = false) {
  type Result = { tasks: T[]; seat_names?: SeatNames; decisions?: PendingDecision[]; unanswered_follow_ups?: TaskQuestion[] };
  const [data, setData] = useState<{ scope: string; tasks?: T[]; seatNames?: SeatNames; decisions?: PendingDecision[]; questions?: TaskQuestion[]; error?: string }>();
  useEffect(() => {
    if (!scope) return;
    const controller = new AbortController();
    let timer: number | undefined;
    let loading = false;
    const load = async () => {
      if (loading || controller.signal.aborted) return;
      window.clearTimeout(timer);
      loading = true;
      try {
        const url = "/api/v1/tasks?server_id=" + encodeURIComponent(server) + (includeDecisions ? "&include_decisions=true&include_seat_names=true" : "");
        const result = await request<Result>(url, {
          signal: controller.signal,
        });
        if (!controller.signal.aborted) setData({ scope, tasks: result.tasks ?? [], seatNames: result.seat_names, decisions: result.decisions, questions:result.unanswered_follow_ups });
      } catch (e) {
        if (!controller.signal.aborted) setData({ scope, error: e instanceof Error ? e.message : "Task status unavailable." });
      } finally {
        loading = false;
        if (live && !controller.signal.aborted && !document.hidden) timer = window.setTimeout(load, 15000);
      }
    };
    const resume = () => {
      if (document.hidden) window.clearTimeout(timer);
      else void load();
    };
    if (live) document.addEventListener("visibilitychange", resume);
    if (!live || !document.hidden) void load();
    return () => {
      controller.abort();
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", resume);
    };
  }, [server, scope, version, live, includeDecisions]);
  return scope && data?.scope === scope ? data : undefined;
}

export function TaskWait({ wait, open }: { wait?: WaitReason; open: (seq: number) => void }) {
  if (!wait) return null;
  const { reason, step, notice, blocked } = waitDescription(wait);
  const Icon = blocked ? CircleAlert : Clock3;
  const seq = wait.notice_seq;
  const question = wait.question_seq;
  const detail = ["duplicate", "write_conflict", "inputs_pending"].includes(wait.reason)
    ? wait.detail : undefined;
  return (
    <aside className="task-wait" data-blocked={blocked} aria-label="Waiting for action">
      <Icon size={15} aria-hidden />
      <div>
        <div className="task-wait-title">
          <b>{reason}{detail && " · " + detail}</b>
          <span>{step}{wait.on_name && " · " + wait.on_name}</span>
        </div>
        <div className="task-wait-next">{wait.next}</div>
        {question ? (
          <button type="button" onClick={() => open(question)} className="task-source-link">
            Open question #{question}
          </button>
        ) : seq && wait.notice && (
          <button type="button" onClick={() => open(seq)} className="task-source-link">
            Notice #{seq} · {notice}
          </button>
        )}
      </div>
    </aside>
  );
}
