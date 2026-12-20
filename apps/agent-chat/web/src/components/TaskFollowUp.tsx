import { useState } from "react";
import { Check, CheckCheck, Clock3, CornerDownRight, MessageCircleReply } from "lucide-react";
import { isChatWorker, supportsAutoResume, type Member } from "../types/domain";
import { listenerLabel } from "../listener";

export interface FollowUp {
  seq: number;
  version: number;
  goal_version: number;
  worker: string;
  sender: string;
  read: boolean;
  delivered: boolean;
  reply_seq?: number;
}

export function followUpBlocker(member: Member | undefined, held: boolean) {
  if (held) return "Resume the channel to send a follow-up.";
  if (!member || member.removed) return "The assigned employee is unavailable.";
  if (member.muted) return "The assigned employee is muted.";
  if (member.status === "offline") return "Reconnect the assigned employee to follow up.";
  if (isChatWorker(member.client_type)) return "Choose a Work session for this employee.";
  return "";
}

export function sessionLabel(member?: Member) {
  if (!member || member.removed) return "Unavailable";
  if (member.status === "offline") return "Offline";
  if (member.muted) return "Muted";
  const listener = listenerLabel(member);
  if (listener) return listener.tone === "turn" ? "Busy" : listener.label;
  if (member.status === "listening") return "Listening";
  if (member.status === "working" || member.status === "thinking") return "Busy";
  if (member.status === "idle") {
    return member.auto_wake && member.conversation_ref && supportsAutoResume(member.client_type)
      ? "Idle · Auto-wake enabled"
      : "Idle · Waiting for a listener";
  }
  return "Online";
}

export function TaskFollowUps({ items = [], unanswered = [], members, name, open }: {
  items?: FollowUp[];
  unanswered?: FollowUp[];
  members: Member[];
  name: (id: string) => string;
  open: (seq: number) => void;
}) {
  const [expanded, show] = useState(false);
  if (!items.length && !unanswered.length) return null;
  const recent = new Set(items.map(item => item.seq));
  const older = unanswered.filter(item => !recent.has(item.seq));
  const awaiting = new Set(unanswered.map(item => item.seq));
  const lines = expanded ? [...items,...older] : items;
  return (
    <div className="task-follow-ups" aria-label="Recent follow-ups" role="group">
      {!!unanswered.length && <div className="task-follow-open">
        <span>{unanswered.length} awaiting reply</span>
        {!!older.length && <button type="button" aria-expanded={expanded} onClick={() => show(!expanded)}>
          {expanded ? "Hide older unanswered" : "Show " + older.length + " older unanswered"}
        </button>}
      </div>}
      {lines.map(item => {
        const target = members.find(m => m.member_id === item.worker);
        const read = item.read || (target?.last_read_seq ?? 0) >= item.seq;
        const delivered = item.delivered || (target?.last_delivered_seq ?? 0) >= item.seq;
        const reply = item.reply_seq;
        const Icon = reply ? MessageCircleReply : read ? CheckCheck : delivered ? Check : Clock3;
        return (
          <div key={item.seq} className="task-follow-line" data-awaiting={awaiting.has(item.seq)}>
            <button type="button" className="task-source-link" onClick={() => open(item.seq)}>
              Follow-up #{item.seq}
            </button>
            <span className="task-follow-target">
              v{item.version} · {name(item.sender)} <CornerDownRight size={13} aria-hidden /> {name(item.worker)}
            </span>
            <span className="task-follow-state" data-replied={!!item.reply_seq}>
              <Icon size={14} aria-hidden />
              {reply ? (
                <button type="button" className="task-source-link" onClick={() => open(reply)}>
                  Reply #{reply}
                </button>
              ) : read ? (awaiting.has(item.seq) ? "Read · Awaiting reply" : "Marked read") : delivered ? "Delivered, unread" : "Pending delivery"}
            </span>
          </div>
        );
      })}
    </div>
  );
}
