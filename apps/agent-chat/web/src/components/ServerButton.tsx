import { useState } from "react";
import { createPortal } from "react-dom";
import type { Attention, Room, Server } from "../types/domain";
import "../styles/server-activity.css";

const priorities = ["mentions", "blockers", "updates", "urgent", "pending"] as const;
const keys = ["conversations", ...priorities] as const;
export const activityLabels = {
  conversations: "Unread messages",
  mentions: "Mentions and replies",
  blockers: "Blockers and changes requested",
  urgent: "Approvals awaiting a decision",
  pending: "Questions and pending reviews",
  updates: "Progress and approved reviews",
};

export function activity(room: Room): Attention {
  if (room.archived || room.channel_type === "roadmap")
    return { conversations: 0, mentions: 0, blockers: 0, urgent: 0, pending: 0, updates: 0 };
  return (
    room.attention ?? {
      conversations: room.unread_count,
      mentions: 0,
      blockers: 0,
      urgent: 0,
      pending: room.open_question_count ?? 0,
      updates: 0,
    }
  );
}

export const compactCount = (n: number) => (n > 99 ? "99+" : String(n));

export function ServerButton({
  server,
  channels,
  current,
  active,
  tone,
  initials,
  choose,
  reveal,
}: {
  server: Server;
  channels: Room[];
  current: boolean;
  active: string;
  tone: number;
  initials: string;
  choose: (slug: string) => void;
  reveal: (slug: string) => void;
}) {
  const [top, setTop] = useState<number>();
  const count: Attention = { conversations: 0, mentions: 0, blockers: 0, urgent: 0, pending: 0, updates: 0 };
  const destinations = new Map<keyof Attention, Room[]>();
  for (const room of channels) {
    const summary = activity(room);
    for (const key of keys) {
      if (!summary[key]) continue;
      count[key] += summary[key];
      const list = destinations.get(key) ?? [];
      list.push(room);
      destinations.set(key, list);
    }
  }
  const lines = keys.filter((key) => count[key] > 0);
  const unread = !!(count.conversations || count.mentions || count.blockers || count.updates);
  const describe = (key: keyof Attention) => activityLabels[key] + " (" + count[key] + ")";
  const show = (node: HTMLElement) => {
    const rect = node.getBoundingClientRect();
    setTop(Math.max(8, Math.min(rect.top, window.innerHeight - 60 - lines.length * 28)));
  };
  function jump(key: keyof Attention) {
    const targets = destinations.get(key);
    if (!targets?.length) return;
    const index = targets.findIndex((target) => target.slug === active);
    const room = targets[(index + 1) % targets.length]!;
    setTop(undefined);
    reveal(room.slug);
  }
  return (
    <div
      className={"server-activity tone-" + tone}
      onMouseEnter={(e) => show(e.currentTarget)}
      onMouseLeave={() => setTop(undefined)}
      onFocus={(e) => show(e.currentTarget)}
      onBlur={() => setTop(undefined)}
      onKeyDown={(e) => {
        if (e.key === "Escape") setTop(undefined);
      }}
    >
      <button
        className={"server-dot" + (unread ? " has-conversation" : "")}
        aria-label={server.name}
        aria-current={current}
        aria-description={lines.map(describe).join(". ")}
        onClick={() => {
          if (count.conversations && (!current || !destinations.get("conversations")?.some((r) => r.slug === active))) {
            jump("conversations");
            return;
          }
          const prior = window.sessionStorage.getItem("server_channel_" + server.id);
          const target = channels.find((c) => c.slug === prior && !c.archived) ?? channels[0];
          if (target) choose(current ? active : target.slug);
          setTop(undefined);
        }}
      >
        {initials}
      </button>
      {lines.filter((key) => key !== "conversations").map((key) => (
        <button
          key={key}
          className="activity-dot"
          data-activity={key}
          aria-label={server.name + " / " + describe(key)}
          onClick={() => jump(key)}
        >
          {compactCount(count[key])}
        </button>
      ))}
      {top !== undefined &&
        createPortal(
          <div className="activity-hint" aria-hidden="true" style={{ top }}>
            <strong>{server.name}</strong>
            {lines.map((key) => (
              <div key={key}>
                <i data-activity={key} />
                {activityLabels[key]}
                <b>{count[key]}</b>
              </div>
            ))}
          </div>,
          document.body,
        )}
    </div>
  );
}
