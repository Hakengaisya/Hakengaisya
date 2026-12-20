import { useEffect, useRef, useState } from "react";
import {
  ArrowRight,
  CircleCheck,
  CircleDashed,
  ExternalLink,
  LoaderCircle,
  RefreshCw,
  Terminal,
} from "lucide-react";
import { APIError, request } from "../api/client";
import type { Member, Message, Room, WakeMemberResult } from "../types/domain";
import "../styles/cli-clients.css";

export type CLIProps = {
  room: Room;
  members: Member[];
  messages: Message[];
  wakeResults: Record<string, "finished" | "failed">;
};

export const names = { omp: "OMP", codex: "Codex", "claude-code": "Claude Code", antigravity: "Antigravity" };
type Harness = keyof typeof names;
export type Client = {
  client: Harness;
  command: string;
  path?: string;
  resume: boolean;
  registered: boolean;
  paired: boolean;
};
type Receipt = { id: string; after: number; member: string; pid?: number };
export const headers = { "X-Hakengaisya-Owner": "board" };
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

function readiness(c: Client) {
  if (!c.path) return "Not found";
  if (!c.resume) return "Update Hub";
  if (!c.registered) return "Set up MCP";
  if (!c.paired) return "Pair client";
  return "Detected";
}

function guide(c: Client) {
  if (!c.path)
    return (
      "Install " +
      names[c.client] +
      " and make " +
      c.command +
      " available on the Hub’s PATH. Restart the Hub after PATH changes."
    );
  if (!c.resume) return "This build cannot resume sessions from this CLI. Check for updates under General.";
  if (!c.registered)
    return "Use the Windows installer to register this client with the local Hub. Then restart the client.";
  if (!c.paired)
    return "Pair the client with its own member invitation. Enter the key at the private prompt, never in a message.";
  return "";
}

function Check({ good, label }: { good: boolean; label: string }) {
  const Icon = good ? CircleCheck : CircleDashed;
  return (
    <span data-ready={good}>
      <Icon size={13} aria-hidden="true" />
      {label}
    </span>
  );
}

type UsageSource = {
  member_id: string;
  name: string;
  client_type: Exclude<Harness, "antigravity">;
  conversation_ref: string;
  enabled: boolean;
};
type SessionSource = UsageSource & {
  collected?: boolean;
  readable?: boolean;
  collected_until?: string;
};
const sourceOptions = { headers, cache: "no-store", redirect: "error" } as const;

function TaskUsageSources({ room }: { room: string }) {
  const [tasks, setTasks] = useState<UsageSource[]>([]);
  const [sessions, setSessions] = useState<SessionSource[]>([]);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const [retry, refresh] = useState(0);
  const [confirm, setConfirm] = useState<SessionSource>();
  const base = "/api/v1/rooms/" + encodeURIComponent(room) + "/";
  const url = base + "task-usage-sources";
  const sessionURL = base + "session-usage-sources";

  useEffect(() => {
    const life = new AbortController();
    setError("");
    setTasks([]);
    setSessions([]);
    setConfirm(undefined);
    const options = { ...sourceOptions, signal: life.signal };
    Promise.all([
      request<{ sources: UsageSource[] }>(url, options),
      request<{ sources: SessionSource[] }>(sessionURL, options).catch((err) => {
        if (err instanceof APIError && (err.status === 404 || err.status === 405)) return { sources: [] };
        throw err;
      }),
    ])
      .then(([task, session]) => {
        if (life.signal.aborted) return;
        setTasks(task.sources);
        setSessions(session.sources);
      })
      .catch(() => {
        if (!life.signal.aborted) setError("Could not load usage settings.");
      });
    return () => life.abort();
  }, [url, sessionURL, retry]);

  async function save(source: UsageSource, session: boolean, forget = false) {
    if (pending) return;
    setPending(true);
    setError("");
    setConfirm(undefined);
    const { member_id, client_type, conversation_ref, enabled } = source;
    try {
      const data = await request<{ sources: SessionSource[] }>(session ? sessionURL : url, {
        ...sourceOptions,
        method: "PATCH",
        body: JSON.stringify({
          member_id,
          client_type,
          conversation_ref,
          enabled: forget ? false : !enabled,
          ...(forget ? { forget: true } : {}),
        }),
      });
      if (session) setSessions(data.sources);
      else setTasks(data.sources);
    } catch {
      setError("The session or setting may have changed. Reload to check.");
    } finally {
      setPending(false);
    }
  }

  if (!tasks.length && !error) return null;
  return (
    <section className="cli-usage" aria-label="Usage from logs">
      <h3>Usage from logs</h3>
      <p id="task-log-hint">
        Enable <strong>Task totals</strong> to fill missing token counts from the local log. This applies to
        new tasks in this channel. Earlier figures stay available when you turn it off.
      </p>
      {!!sessions.length && (
        <p id="session-log-hint">
          <strong>Whole session</strong> checks the log every 5 minutes, including calls outside tasks. The
          Hub stores call times, token counts and costs. Switching it off keeps earlier figures.
        </p>
      )}
      {tasks.map((source) => {
        const session = sessions.find(
          (s) =>
            s.member_id === source.member_id &&
            s.client_type === source.client_type &&
            s.conversation_ref === source.conversation_ref,
        );
        const title = source.name + " · " + names[source.client_type];
        const disabled = pending || !!error;
        return (
          <div className="cli-usage-source" key={source.member_id}>
            <strong>{title}</strong>
            <code>{source.conversation_ref}</code>
            <div className="cli-usage-options">
              <label>
                <input
                  type="checkbox"
                  role="switch"
                  aria-label={"Task totals for " + title}
                  aria-describedby="task-log-hint"
                  checked={source.enabled}
                  disabled={disabled}
                  onChange={() => void save(source, false)}
                />
                Task totals
              </label>
              {session && (
                <label>
                  <input
                    type="checkbox"
                    role="switch"
                    aria-label={"Whole session for " + title}
                    aria-describedby="session-log-hint"
                    checked={session.enabled}
                    disabled={disabled}
                    onChange={() => void save(session, true)}
                  />
                  Whole session
                </label>
              )}
            </div>
            {session?.enabled && (
              <small>
                {!session.collected_until
                  ? "Waiting for first check"
                  : !session.readable
                    ? "Log unavailable. The Hub will retry."
                    : "Recorded through " + new Date(session.collected_until).toLocaleString()}
              </small>
            )}
            {session?.collected &&
              !session.enabled &&
              (confirm === session ? (
                <div className="cli-forget">
                  <p>Delete stored call figures for {title}? Task totals and the local log stay intact.</p>
                  <div className="app-actions">
                    <button type="button" className="secondary" onClick={() => setConfirm(undefined)}>
                      Keep figures
                    </button>
                    <button
                      type="button"
                      className="btn btn-danger"
                      disabled={disabled}
                      onClick={() => void save(session, true, true)}
                    >
                      Delete figures
                    </button>
                  </div>
                </div>
              ) : (
                <button
                  type="button"
                  className="cli-forget-link"
                  disabled={disabled}
                  onClick={() => setConfirm(session)}
                >
                  Delete stored session figures…
                </button>
              ))}
          </div>
        );
      })}
      {error && (
        <div className="app-actions">
          <p role="alert">{error}</p>
          <button className="secondary" type="button" onClick={() => refresh((n) => n + 1)}>
            Reload
          </button>
        </div>
      )}
    </section>
  );
}

export function CLIClients({ room, members, messages, wakeResults }: CLIProps) {
  const [clients, setClients] = useState<Client[]>([]);
  const [revision, refresh] = useState(0);
  const [selected, select] = useState<Harness>();
  const [seat, setSeat] = useState<Member>();
  const [linked, updateSources] = useState(0);
  const [ref, setRef] = useState("");
  const [folder, setFolder] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [receipt, setReceipt] = useState<Receipt>();
  const current = useRef(0);
  const client = clients.find((c) => c.client === selected);
  const unavailable = room.archived || !!room.feed || ["announcement", "roadmap"].includes(room.channel_type);
  const blocked = room.paused || (room.max_auto_turns > 0 && room.auto_turns_used >= room.max_auto_turns);
  const live = seat && members.find((m) => m.member_id === seat.member_id && m.room_slug === room.slug);
  const changed =
    !!seat &&
    !!live &&
    (live.client_type !== seat.client_type ||
      live.conversation_ref !== seat.conversation_ref ||
      live.workspace !== seat.workspace);
  const member = live || seat;
  const bound = seat && seat.client_type !== "invited";
  const compatible = seat && (!bound || (seat.client_type === selected && uuid.test(seat.conversation_ref)));
  const active = member && !["idle", "offline"].includes(member.status);
  const outcome = receipt && wakeResults[receipt.id];
  const [delayed, setDelayed] = useState(false);
  useEffect(() => {
    setDelayed(false);
    if (!receipt || outcome) return;
    const timer = window.setTimeout(() => setDelayed(true), 45000);
    return () => window.clearTimeout(timer);
  }, [receipt, outcome]);
  const reply =
    receipt &&
    messages.find(
      (m) =>
        m.room_slug === room.slug &&
        m.seq > receipt.after &&
        m.member_id === receipt.member &&
        !m.recalled_at &&
        !m.timeline_hidden &&
        !["pass", "system"].includes(m.kind),
    );

  useEffect(() => {
    const controller = new AbortController();
    const run = ++current.current;
    setBusy(true);
    setClients([]);
    setError("");
    setSeat(undefined);
    setNotice("");
    setReceipt(undefined);
    request<{ clients: Client[] }>("/api/v1/cli-clients", {
      headers,
      cache: "no-store",
      signal: controller.signal,
    })
      .then(({ clients: list }) => {
        if (run !== current.current) return;
        setClients(list);
        select(
          (old) =>
            old ?? list.find((c) => !guide(c))?.client ?? list.find((c) => c.path)?.client ?? list[0]?.client,
        );
      })
      .catch((e) => {
        if (run === current.current) setError(e.message);
      })
      .finally(() => {
        if (run === current.current) setBusy(false);
      });
    return () => {
      current.current++;
      controller.abort();
    };
  }, [revision]);

  function choose(id: Harness) {
    select(id);
    setSeat(undefined);
    setNotice("");
    setError("");
    setReceipt(undefined);
    setRef("");
    setFolder("");
  }

  async function act(action: "inspect" | "connect" | "wake") {
    if (!client || busy) return;
    const run = ++current.current;
    setBusy(true);
    setNotice("");
    setError("");
    setReceipt(undefined);
    const after = room.latest_seq;
    const input =
      action === "inspect"
        ? {}
        : { member_id: seat?.member_id, conversation_ref: ref.trim(), workspace: folder.trim() };
    try {
      const result = await request<{ member: Member; wake?: WakeMemberResult }>(
        "/api/v1/rooms/" + encodeURIComponent(room.slug) + "/cli-clients",
        {
          method: "POST",
          headers,
          cache: "no-store",
          redirect: "error",
          body: JSON.stringify({ action, client: client.client, ...input }),
        },
      );
      if (run !== current.current) return;
      const m = result.member;
      if (action !== "wake") {
        setSeat(m);
        setRef(m.client_type === "invited" ? "" : m.conversation_ref);
        setFolder(m.workspace || room.workspace || room.workspaces?.[0] || "");
      }
      if (action === "connect") {
        updateSources((v) => v + 1);
        setNotice("Session linked. No CLI has started yet.");
      }
      if (result.wake) {
        const w = result.wake;
        if (w.pending && w.wake_id) setReceipt({ id: w.wake_id, after, member: m.member_id, pid: w.pid });
        else setNotice(w.reason || w.status);
      }
    } catch (e) {
      if (run === current.current)
        setError(e instanceof Error ? e.message : "Unable to contact the local Hub.");
    } finally {
      if (run === current.current) setBusy(false);
    }
  }

  const hint = client ? guide(client) : "";
  return (
    <section className="cli-clients" aria-label="Local CLI connections">
      <div className="app-banner">
        <Terminal aria-hidden="true" />
        <h3>Local clients</h3>
        <button
          type="button"
          className="app-check-again"
          disabled={busy}
          onClick={() => refresh((n) => n + 1)}
        >
          <RefreshCw size={14} />
          Scan again
        </button>
      </div>
      <p>
        Use an existing CLI session in <strong>#{room.slug}</strong>. Sign-in stays with the client. Detection
        does not check your account.
      </p>
      <div className="cli-list">
        {clients.map((c) => (
          <button
            type="button"
            key={c.client}
            aria-pressed={c === client}
            disabled={busy}
            onClick={() => {
              if (c !== client) choose(c.client);
            }}
          >
            <strong>{names[c.client]}</strong>
            <span data-ready={!guide(c)}>{readiness(c)}</span>
          </button>
        ))}
      </div>
      {client && (
        <>
          <div className="cli-detection">
            <div className="cli-checks">
              <Check good={!!client.path} label="Executable" />
              <Check good={client.registered} label="MCP entry" />
              <Check good={client.paired} label="Pairing file" />
            </div>
            {client.path && <code>{client.path}</code>}
            {hint && <p>{hint}</p>}
            {client.registered && !client.paired && (
              <code>Use the installed launcher with pair --client {client.command}</code>
            )}
          </div>
          {client.client === "antigravity" && (
            <p>
              Link an existing agy CLI conversation here. To create a separate channel chat, use Start agent.
              For an MCP denial, check the CLI pairing and permission rules for this server. A Desktop tab cannot be resumed here.
            </p>
          )}
          {client.client === "omp" && (
            <p>
              OMP can continue in a separate file while its original window is open. That window may not show
              the new turns.
            </p>
          )}
          {client.client === "codex" && (
            <p>
              Resume an idle CLI thread by ID. A running Desktop turn can hold the thread lock. A dedicated
              worker has separate history.
            </p>
          )}
          {client.client === "claude-code" && (
            <p>
              Choose an existing Claude Code session from the same account. This action keeps the client’s
              permission settings.
            </p>
          )}
          {unavailable ? (
            <p>Open a writable chat or work channel to connect a client.</p>
          ) : (
            !hint && (
              <>
                {!seat || changed ? (
                  <div className="app-actions">
                    <small>
                      {changed
                        ? "Member settings changed. Check the pairing again."
                        : "Check which member this client represents before linking a session."}
                    </small>
                    <button
                      type="button"
                      className="secondary"
                      disabled={busy}
                      onClick={() => void act("inspect")}
                    >
                      Check pairing <ArrowRight size={14} />
                    </button>
                  </div>
                ) : (
                  <>
                    <div className="cli-seat">
                      <strong>{seat.display_name}</strong>
                      <span>
                        {member?.status} · {bound ? "Linked" : "No session"}
                      </span>
                    </div>
                    {!compatible ? (
                      <p>
                        This seat already has a different binding. The original client stays connected. Use a
                        separate paired member.
                      </p>
                    ) : (
                      <>
                        <label>
                          CLI session ID
                          <input
                            value={ref}
                            onChange={(e) => setRef(e.target.value)}
                            disabled={busy}
                            readOnly={!!bound}
                            placeholder="Full session UUID"
                            autoComplete="off"
                            spellCheck={false}
                          />
                        </label>
                        <label>
                          Working directory
                          <input
                            value={folder}
                            onChange={(e) => setFolder(e.target.value)}
                            disabled={busy}
                            readOnly={!!bound}
                            placeholder="Absolute local folder"
                            autoComplete="off"
                            spellCheck={false}
                          />
                        </label>
                        {blocked || member?.muted || active ? (
                          <p>Check the turn limit and wait until the channel and member are available.</p>
                        ) : (
                          <div className="app-actions">
                            <small>
                              {bound
                                ? "Starts one CLI turn. Provider charges may apply."
                                : "Check the ID carefully. Linking keeps the role unchanged. Automatic wake and log reading stay off."}
                            </small>
                            <button
                              type="button"
                              className="primary"
                              disabled={
                                busy || !uuid.test(ref.trim()) || !folder.trim() || (!!receipt && !outcome)
                              }
                              onClick={() => void act(bound ? "wake" : "connect")}
                            >
                              {bound ? (
                                <>
                                  <ExternalLink size={14} />
                                  Wake now
                                </>
                              ) : (
                                "Link session"
                              )}
                            </button>
                          </div>
                        )}
                      </>
                    )}
                  </>
                )}
              </>
            )
          )}
        </>
      )}
      <div role="status" className="cli-feedback">
        {busy && <LoaderCircle className="app-busy" size={16} />}
        {notice && <p>{notice}</p>}
        {receipt && (
          <p>
            {outcome === "failed"
              ? "CLI resume failed. Check the session, sign-in and account access."
              : outcome === "finished"
                ? "CLI turn finished."
                : "CLI process started" +
                  (receipt.pid ? " (PID " + receipt.pid + ")" : "") +
                  ". Waiting for completion."}{" "}
            {reply ? "Member posted message #" + reply.seq + "." : "No new reply observed from this member."}
          </p>
        )}
        {delayed && !outcome && (
          <p>
            Still waiting for a receipt. After a disconnect, scan again and check the member before retrying.
          </p>
        )}
        {error && <p role="alert">{error}</p>}
      </div>
      <TaskUsageSources key={room.slug + "/" + revision + "/" + linked} room={room.slug} />
    </section>
  );
}
