import React, { useState } from "react";
import { ChevronRight, UserPlus, X } from "lucide-react";
import {
  type Directory,
  type Member,
  type Room,
  getClientVisual,
  supportsAutoResume,
} from "../types/domain";
import { Badges, GroupDetails } from "./AccessGroups";
import { floorLabel, floorPosition } from "../speech";
import { deliveryGap, listenerLabel } from "../listener";
import { exactMessageTime } from "../messageTime";
import { AntigravitySwitch } from "./AntigravitySwitch";
import { Dialog, initials, type Present } from "./Workspace";

const STATUS_REASONS: Record<string, string> = {
  explicit_offline: "went offline",
  mcp_disconnected: "connection closed",
  left_room: "left the channel",
  stale_timeout: "activity timed out",
  access_revoked: "access revoked · handoff needed",
};

// Away members show why they stopped responding, so a closed connection is not mistaken for a deliberate exit.
function statusText(m: Member): string {
  const reason = (m.status === "offline" || m.status === "idle") && m.status_reason;
  if (!reason && m.status === "offline" && m.client_type === "invited") return "Awaiting connection";
  if (m.status === "listening" && m.listener_active === false) return "online";
  return reason ? `${m.status} · ${STATUS_REASONS[reason] ?? reason}` : m.status;
}

interface MembersPanelProps {
  directory: Directory;
  present: Present;
  room: Room;
  members: Member[];
  humanNickname: string;
  mobileOpen: boolean;
  onCloseMobile: () => void;
  onUpdateMember: (
    memberId: string,
    patch: {
      display_name?: string;
      role?: string;
      muted?: boolean;
      auto_wake?: boolean;
      client_type?: string;
    },
  ) => Promise<void>;
  onSetMemberStatus: (memberId: string, status: Member["status"]) => Promise<void>;
  onWakeMember: (memberId: string, force?: boolean) => Promise<void>;
  onRemoveMember: (memberId: string) => Promise<void>;
  onOpenConnect: () => void;
}

export const MembersPanel: React.FC<MembersPanelProps> = (p) => {
  const { members, room, directory, present } = p;
  const [id, select] = useState("");
  const active = members.find((m) => m.member_id === id);
  const agents = members.filter((m) => !m.is_human && !m.removed);
  const owner = !directory.self;
  const profile = (m: Member) => directory.people?.find((a) => a.seats[room.slug] === m.member_id);
  const groups: [string, Member[]][] = [
    ["Working", agents.filter((m) => ["working", "thinking"].includes(m.status))],
    ["Online", agents.filter((m) => ["online", "listening"].includes(m.status))],
    ["Away", agents.filter((m) => ["idle", "offline"].includes(m.status))],
  ];
  const [sure, confirm] = useState(false);
  const user = members.find((m) => m.is_human)?.display_name ?? p.humanNickname;
  const listening = agents.filter((m) => !m.muted && m.status !== "offline" && m.listener_active).length;
  const observed = agents.some((m) => m.listener_active !== undefined);
  const connected = agents.filter((m) => !["idle", "offline"].includes(m.status)).length;
  const info = (m: Member) =>
    m.client_type === "invited" ? m.role : m.role || getClientVisual(m.client_type, false).label;
  const gap = active && deliveryGap(active);
  return (
    <>
    <aside className={"roster" + (p.mobileOpen ? " visible" : "")} aria-label="Channel people">
      <header>
        <h2>
          People <span>{agents.length + (owner || members.some((m) => m.is_human) ? 1 : 0)}</span>
        </h2>
        <button className="plain roster-close" aria-label="Close people" onClick={p.onCloseMobile}>
          <X />
        </button>
      </header>
      <div className="roster-scroll">
        {(owner || members.some((m) => m.is_human)) && (
          <section>
            <h3>Owner</h3>
            <button className="person" disabled={!owner} onClick={() => present("profile")}>
              <span className="face">
                {initials(user)}
                {owner && <i className="connected" />}
              </span>
              <span>
                <strong>
                  {user}
                  {owner && <small>You</small>}
                </strong>
                <small>Workspace owner</small>
              </span>
            </button>
          </section>
        )}
        {groups.map(
          ([title, list]) =>
            list.length > 0 && (
              <section key={title}>
                <h3>
                  {title} <span>{list.length}</span>
                </h3>
                {list.map((m) => {
                  const floor = floorPosition(room, m.member_id);
                  const listener = listenerLabel(m);
                  return (
                    <button
                      className="person"
                      disabled={!owner}
                      key={m.member_id}
                      onClick={() => {
                        confirm(false);
                        select(m.member_id);
                      }}
                    >
                      <span className={"face " + m.status}>
                        {initials(m.display_name)}
                        <i className={m.status} />
                      </span>
                      <span>
                        <strong>
                          {m.display_name}
                          {m.member_id === directory.self?.seats[room.slug] && <small>You</small>}
                        </strong>
                        <small className="presence-description" title={listener?.detail}>
                          {info(m)} · {listener && listener.tone !== "turn" ? (
                            <span data-listener={listener.tone}>{listener.label}</span>
                          ) : m.muted ? "Muted" : statusText(m)}
                        </small>
                        {floor && (
                          <span className="group-badges">
                            <b data-shade={floor.holder ? "green" : "amber"}>{floorLabel(floor)}</b>
                          </span>
                        )}
                        <Badges tags={m.tags} />
                      </span>
                      {owner && <ChevronRight size={14} />}
                    </button>
                  );
                })}
              </section>
            ),
        )}
        {owner && (
          <section className="roster-add">
            {!agents.length && (
              <>
                <h3>Team</h3>
                <p>{room.min_role === "owner" ? "Only the owner has access." : room.feed ? "Manage members in the source channel." : "No agents have access here yet."}</p>
              </>
            )}
            {!room.feed && room.min_role !== "owner" && (
              <button onClick={() => present("access")}>
                <UserPlus size={15} />
                Member access
              </button>
            )}
            {agents.length > 0 && !room.feed && room.min_role !== "owner" && (
              <button onClick={p.onOpenConnect}>
                <UserPlus size={15} />
                Invite member
              </button>
            )}
          </section>
        )}
      </div>
      <div className="roster-foot">
        <span>
          <span className="status-light" data-connected={observed ? listening > 0 : connected > 0} />
          {observed ? `${listening} listening` : `${connected} online`}
        </span>
        {room.channel_type === "roadmap" ? <span>Roadmap</span> : room.channel_type === "announcement" ? (
          <span>{room.feed ? "Read only" : room.comments_enabled ? "Comments open" : "Comments closed"}</span>
        ) : owner ? (
          <button
            className="plain"
            title="Change turn limits"
            aria-label="Change turn limits"
            onClick={() => present("channels")}
          >
            Turns {room.auto_turns_used} / {room.max_auto_turns || "∞"}
          </button>
        ) : (
          <span title="Automatic turns used">
            Turns {room.auto_turns_used} / {room.max_auto_turns || "∞"}
          </span>
        )}
      </div>
    </aside>
      {owner && active && active.status_reason === "access_revoked" && (
        <Dialog title={active.display_name} close={() => select("")}>
          <div className="ws-fields">
            <strong>Access revoked</strong>
            <p>Open Work to replace this member or release their position. The last handoff frees their seat and keeps the original task history.</p>
            <footer><button type="button" className="secondary" onClick={() => select("")}>Close</button></footer>
          </div>
        </Dialog>
      )}
      {owner && active && active.status_reason !== "access_revoked" && (
        <Dialog title={active.display_name} close={() => select("")}>
          <form
            className="ws-fields"
            onSubmit={(e) => {
              e.preventDefault();
              const d = new FormData(e.currentTarget);
              void p.onUpdateMember(id, {
                display_name: String(d.get("name")),
                role: String(d.get("role")),
              });
              select("");
            }}
          >
            <p>
              {statusText(active)} · {active.client_type}
            </p>
            <p>Last activity · <time dateTime={active.last_seen_at}>{exactMessageTime(active.last_seen_at) || "Unknown"}</time></p>
            {gap
              ? <p><strong>Delivery ahead of read position</strong><br />{gap}</p>
              : <p>Read #{active.last_read_seq} · Delivered {active.last_delivered_seq == null ? "unknown" : "#" + active.last_delivered_seq}</p>}
            {listenerLabel(active) && <p>{listenerLabel(active)?.detail}</p>}
            {active.status_reason === "stale_timeout" && (
              <p>Last activity records what the Hub observed. Check the client's wait and notification history to find when it stopped responding.</p>
            )}
            {active.status === "offline" && !active.status_reason && active.client_type === "invited" && (
              <p>Access granted. This seat is waiting for a client. Resume the conversation and listen on all its channels.</p>
            )}
            <GroupDetails groups={(directory.groups ?? []).filter((g) => active.tags?.some((t) => t.id === g.id))} />
            {active.client_type === "antigravity" && (
              <AntigravitySwitch key={JSON.stringify([active.room_slug, id, active.conversation_ref, active.workspace])}
                member={active} wake={() => void p.onWakeMember(id)}
                setAutoWake={() => void p.onUpdateMember(id, { auto_wake: !active.auto_wake })} />
            )}
            {active.client_type === "antigravity-worker" && (
              <p>Private Antigravity CLI chat · This channel only</p>
            )}
            {profile(active) ? (
              <button
                type="button"
                className="secondary"
                onClick={() => {
                  select("");
                  present("member", profile(active));
                }}
              >
                Manage channel access
              </button>
            ) : (
              <>
                <label>
                  Display name
                  <input name="name" defaultValue={active.display_name} required maxLength={64} />
                </label>
                <label>
                  Job title
                  <input name="role" defaultValue={active.role} maxLength={64} />
                </label>
                {active.conversation_ref && (
                  <label>
                    Conversation
                    <input readOnly value={active.conversation_ref} onFocus={(e) => e.target.select()} />
                  </label>
                )}
                {active.workspace && (
                  <label>
                    Workspace
                    <input readOnly value={active.workspace} onFocus={(e) => e.target.select()} />
                  </label>
                )}
                {supportsAutoResume(active.client_type) && (
                  <div className="form-buttons">
                    <button
                      type="button"
                      className="secondary"
                      onClick={() => void p.onUpdateMember(id, { auto_wake: !active.auto_wake })}
                    >
                      Auto-wake {active.auto_wake ? "on" : "off"}
                    </button>
                    <button type="button" className="secondary" onClick={() => void p.onWakeMember(id)}>
                      Wake now
                    </button>
                    {["codex", "codex-worker"].includes(active.client_type) && !active.conversation_ref.startsWith("local-") && (
                      <button
                        type="button"
                        className="secondary"
                        onClick={() =>
                          void p.onUpdateMember(id, {
                            client_type: active.client_type === "codex" ? "codex-worker" : "codex",
                          })
                        }
                      >
                        {active.client_type === "codex" ? "Use dedicated worker" : "Use original session"}
                      </button>
                    )}
                  </div>
                )}
              </>
            )}
            <div className="form-buttons">
              <button
                type="button"
                className="secondary"
                onClick={() => void p.onUpdateMember(id, { muted: !active.muted })}
              >
                {active.muted ? "Unmute" : "Mute"}
              </button>
              <button
                type="button"
                className="secondary"
                onClick={() =>
                  void p.onSetMemberStatus(id, active.status === "offline" ? "idle" : "offline")
                }
              >
                {active.status === "offline" ? "Set idle" : "Take offline"}
              </button>
              {!profile(active) && (
                <button
                  type="button"
                  className="danger"
                  onClick={() => {
                    if (!sure) {
                      confirm(true);
                      return;
                    }
                    void p.onRemoveMember(id);
                    select("");
                  }}
                >
                  {sure ? "Confirm removal" : "Remove"}
                </button>
              )}
            </div>
            <footer>
              <button type="button" className="secondary" onClick={() => select("")}>
                Close
              </button>
              {!profile(active) && <button className="primary">Save changes</button>}
            </footer>
          </form>
        </Dialog>
      )}
    </>
  );
};
