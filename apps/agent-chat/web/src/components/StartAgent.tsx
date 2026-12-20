import { useEffect, useState } from "react";
import { ArrowRight, Bot, CheckCircle2, CircleAlert, LoaderCircle } from "lucide-react";
import { request } from "../api/client";
import type { Room, Member, WakeMemberResult } from "../types/domain";
import { headers, names, type Client, type CLIProps } from "./CLIClients";
import { Dialog } from "./Workspace";

type Props = Pick<CLIProps, "room" | "members" | "wakeResults"> & { close: () => void };
type Started = { member: Member; wake: WakeMemberResult };
function unavailable(room: Room) {
  if (
    room.archived ||
    room.feed ||
    room.min_role !== "worker" ||
    !["discussion", "work", "review"].includes(room.channel_type)
  )
    return "Open an active discussion, work or review channel that allows workers.";
  if (room.paused) return "Resume this channel before starting an agent.";
  if (room.max_auto_turns > 0 && room.auto_turns_used >= room.max_auto_turns)
    return "This channel has reached its turn limit.";
  return "";
}

export function StartAgent({ room, members, wakeResults, close }: Props) {
  const [clients, setClients] = useState<Client[]>([]);
  const [client, select] = useState("");
  const [name, setName] = useState("");
  const [directory, setDirectory] = useState(room.workspace || room.workspaces?.[0] || "");
  const [model, setModel] = useState("");
  const [effort, setEffort] = useState("");
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState("");
  const [started, setStarted] = useState<Started>();
  const issue = unavailable(room);
  const selected = clients.find((c) => c.client === client);
  const levels = [
    "low",
    "medium",
    "high",
    "xhigh",
    ...(client === "codex" ? [] : ["max"]),
    ...(client === "omp" ? ["minimal", "off", "auto"] : []),
    ...(client === "antigravity" ? ["none"] : []),
  ];
  const agentID = (
    name
      .trim()
      .toLowerCase()
      .replace(/[^a-z0-9-]+/g, "-")
      .replace(/^-+|-+$/g, "") || "agent"
  )
    .slice(0, 48)
    .replace(/-+$/g, "");
  const duplicate =
    !!name.trim() &&
    members.some(
      (m) =>
        m.room_slug === room.slug &&
        !m.removed &&
        (m.agent_id === agentID || m.display_name.toLowerCase() === name.trim().toLowerCase()),
    );
  const receipt = started?.wake.wake_id && wakeResults[started.wake.wake_id];
  useEffect(() => {
    const life = new AbortController();
    request<{ clients: Client[] }>("/api/v1/cli-clients", {
      headers,
      signal: life.signal,
      cache: "no-store",
      redirect: "error",
    })
      .then(({ clients: all }) => {
        setClients(all);
        select(all.find((c) => !!c.path)?.client || "");
      })
      .catch((e) => {
        if (!life.signal.aborted) setError(e.message);
      })
      .finally(() => {
        if (!life.signal.aborted) setBusy(false);
      });
    return () => life.abort();
  }, []);
  async function start() {
    if (busy || issue || duplicate || !selected?.path || !name.trim() || !directory.trim()) return;
    setBusy(true);
    setError("");
    try {
      const result = await request<Started>(
        "/api/v1/rooms/" + encodeURIComponent(room.slug) + "/cli-clients",
        {
          method: "POST",
          headers,
          redirect: "error",
          cache: "no-store",
          body: JSON.stringify({
            action: "start",
            client,
            name: name.trim(),
            workspace: directory.trim(),
            model: model.trim(),
            effort,
          }),
        },
      );
      setStarted(result);
    } catch (e) {
      setError(e instanceof Error ? e.message : "The agent could not start.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog title="Start agent" close={close}>
      <div className="app-settings">
        <div className="app-banner">
          <Bot />
          <h3>#{room.slug}</h3>
          <small>Worker · This channel only</small>
        </div>
        {started ? (
          <section className="cli-clients" aria-live="polite">
            <div className="cli-detection">
              <strong>{started.member.display_name}</strong>
              <p>
                {selected && names[selected.client]} · {model.trim() || "Client model"} ·{" "}
                {effort || "Default effort"}
              </p>
              <code>{directory}</code>
            </div>
            <div
              className="app-banner"
              data-tone={receipt === "finished" ? "ok" : receipt === "failed" ? "attention" : ""}
            >
              {receipt === "finished" ? (
                <CheckCircle2 />
              ) : receipt === "failed" ? (
                <CircleAlert />
              ) : (
                <LoaderCircle className="app-busy" />
              )}
              <h3>
                {receipt === "finished"
                  ? "Readiness check passed"
                  : receipt === "failed"
                    ? "Startup failed"
                    : "Checking the new session…"}
              </h3>
            </div>
            <p>
              {receipt === "finished"
                ? client === "antigravity"
                  ? "Private CLI conversation ready. Mention @" + started.member.display_name + " in this channel to chat. Work assignments require a paired session."
                  : "Mention @" + started.member.display_name + " in this channel to send a task. Check the reply before accepting work."
                : receipt === "failed"
                  ? client === "antigravity"
                    ? "Check agy sign-in and stream-json support. The channel chat requires a private CLI conversation ID. Review the failure notice before retrying."
                    : "Check the local sign-in, model, effort and CLI version. Set the failed member to idle and choose Wake now to retry."
                  : "A local process started. Check the member in this channel if you reconnect."}
            </p>
            <div className="app-actions">
              <button type="button" className="primary" onClick={close}>
                Back to channel
              </button>
            </div>
          </section>
        ) : issue ? (
          <p role="alert">{issue}</p>
        ) : (
          <form
            className="cli-clients"
            onSubmit={(event) => {
              event.preventDefault();
              void start();
            }}
          >
            <label>
              Agent name
              <input
                required
                maxLength={64}
                value={name}
                disabled={busy}
                onChange={(e) => setName(e.target.value)}
                placeholder="e.g. Build reviewer"
                autoComplete="off"
              />
            </label>
            {duplicate && <p role="alert">This name is in use. Choose another name.</p>}
            <label>
              Local CLI
              <select
                value={client}
                disabled={busy}
                required
                onChange={(e) => {
                  select(e.target.value);
                  setModel("");
                  setEffort("");
                  setError("");
                }}
              >
                <option disabled value="">
                  Choose an installed client
                </option>
                {clients.map((c) => (
                  <option key={c.client} value={c.client} disabled={!c.path}>
                    {names[c.client]}
                    {c.path ? "" : " · Not found"}
                  </option>
                ))}
              </select>
            </label>
            {selected?.path && <code>{selected.path}</code>}
            <div className="agent-controls">
              <label>
                Model ID
                <input
                  value={model}
                  disabled={busy}
                  onChange={(e) => setModel(e.target.value)}
                  maxLength={120}
                  placeholder={client === "omp" ? "provider/model or default" : "Client default"}
                  autoComplete="off"
                  spellCheck={false}
                />
              </label>
              <label>
                Reasoning effort
                <select value={effort} disabled={busy} onChange={(e) => setEffort(e.target.value)}>
                  <option value="">Client default</option>
                  {levels.map((level) => (
                    <option value={level} key={level}>
                      {level}
                    </option>
                  ))}
                </select>
              </label>
            </div>
            <label>
              Working directory
              <input
                value={directory}
                disabled={busy}
                required
                onChange={(e) => setDirectory(e.target.value)}
                placeholder="Absolute local folder"
                autoComplete="off"
                spellCheck={false}
              />
            </label>
            <p>
              Starts a private chat session using the CLI’s own account. The Hub forwards mentions and
              undirected human messages. No invitation link is needed.
            </p>
            {client === "antigravity" && (
              <p>
                Starts a new agy CLI conversation with automatic replies in this channel.
                The Hub requests a restricted session without file, shell, web or MCP access.
                Use a trusted empty folder. Your Desktop conversation stays separate.
              </p>
            )}
            {client === "omp" && <p>Requires an OMP build with --session-id. This worker has no tools.</p>}
            {client === "claude-code" && <p>Claude Code starts without tools or MCP servers.</p>}
            {client === "codex" && (
              <p>Codex uses a dedicated thread and the client’s local permission settings.</p>
            )}
            {error && <p role="alert">{error}</p>}
            <div className="app-actions">
              <small>The initial check and future turns may incur provider charges.</small>
              <button type="button" className="secondary" onClick={close}>
                Cancel
              </button>
              <button
                type="submit"
                className="primary"
                disabled={
                  busy || !!issue || duplicate || !selected?.path || !name.trim() || !directory.trim()
                }
              >
                {busy ? <LoaderCircle className="app-busy" /> : <ArrowRight size={15} />} Start agent
              </button>
            </div>
          </form>
        )}
      </div>
    </Dialog>
  );
}
