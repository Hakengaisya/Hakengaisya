import React, { useEffect, useMemo, useState } from "react";
import { Check, Copy, FolderGit2, KeyRound, RefreshCw, Rocket, X } from "lucide-react";
import {
  type InviteAgentResult,
  type Room,
  type ServerMeta,
  buildDetailedJoinPrompt,
  buildQuickJoinCommand,
} from "../types/domain";
import { useBackdropDismiss } from "../hooks/useBackdropDismiss";

interface ConnectModalProps {
  room: Room;
  meta: ServerMeta | null;
  onRegenerateJoinCode: () => Promise<void>;
  onInviteAgent: (input: {
    agent_name: string;
    role?: string;
    harness?: string;
    workspace?: string;
    message?: string;
    spawn?: boolean;
  }) => Promise<InviteAgentResult>;
  onClose: () => void;
  onNotify: (msg: string) => void;
}

type ModalTab = "invite" | "antigravity" | "claude-code" | "codex" | "omp" | "cursor" | "cli";

const workPrompt =
  "\nAdministration examples require explicit permissions. For authorized work, inspect company_board before edits or tests. " +
  "Reuse matching tasks. Invited Leads can register work via company_action intake or delegate via open, department and create. " +
  "Use a stable request_id per source and deliverable. Workers request assignment. Start only your task and confirm working. " +
  "Submit evidence for independent review. Discussion needs no task. " +
  "Check project_question.check_first for an existing card. Use ask_user with project_question.arguments in the source room for project decisions. Keep host approvals in the host. Use kind='open' without options for free text, 'choice' for selections and 'approval' for consent. " +
  "Check each GitHub operation with check_github_access using the actual repository and target. Use the receiving branch for a pull request. " +
  "For GitHub pushes check the current repository and branch via check_git_push. Only normal fast-forwards within host permissions can use a standing grant. " +
  "For invited multi-channel duty on Codex Desktop, stay in the active turn with wait_for_messages(all_channels=true, timeout_sec=30), " +
  "carry forward after_seqs and keep your replies in the channel that sent the message. Do not end the turn until dismissed.";

export const ConnectModal: React.FC<ConnectModalProps> = ({
  room,
  meta,
  onRegenerateJoinCode,
  onInviteAgent,
  onClose,
  onNotify,
}) => {
  const backdropDismiss = useBackdropDismiss(onClose);
  const [tab, setTab] = useState<ModalTab>("invite");
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const [rotatingCode, setRotatingCode] = useState(false);

  // Direct local CLI summon form state
  const [harness, setHarness] = useState<"codex" | "claude-code" | "omp" | "antigravity">("codex");
  const [agentName, setAgentName] = useState("Codex-Reviewer");
  const [agentRole, setAgentRole] = useState("reviewer");
  const [workspace, setWorkspace] = useState(room.workspace ?? room.workspaces?.[0] ?? "");
  const [brief, setBrief] = useState("");
  const [spawning, setSpawning] = useState(false);
  const [spawnResult, setSpawnResult] = useState<InviteAgentResult | null>(null);
  const [spawnError, setSpawnError] = useState("");

  useEffect(() => {
    setWorkspace(room.workspace ?? room.workspaces?.[0] ?? "");
    setSpawnResult(null);
    setSpawnError("");
  }, [room.slug, room.workspace, room.workspaces]);

  const roomSlug = room.slug;
  const joinCode = room.join_code?.trim() ?? "";
  const hubBase = meta?.base_url ?? window.location.origin;
  const mcpHTTP = meta?.mcp_http_url ?? `${hubBase}/mcp`;
  const serviceName = meta?.service || "hakengaisya-room";
  const cliName = meta?.cli_name || "hakengaisya-room";
  const skillName = meta?.skill_name || "company-room";
  const tokenEnvVar = meta?.token_env_var || "HAKENGAISYA_TOKEN";
  const exePath = meta?.executable || cliName;
  const exeJSON = exePath.replace(/\\/g, "\\\\");
  const tokenPlaceholder = `<YOUR_${tokenEnvVar}>`;
  const tokenHeader = meta?.token_required
    ? `,\n      "headers": {\n        "Authorization": "Bearer ${tokenPlaceholder}"\n      }`
    : "";

  const quickJoinCommand = useMemo(() => buildQuickJoinCommand(room, meta) + workPrompt, [room, meta]);
  const etiquettePrompt = useMemo(() => buildDetailedJoinPrompt(room, meta) + workPrompt, [room, meta]);

  const snippets = useMemo(() => {
    const codeFlag = joinCode ? ` --join-code ${joinCode}` : "";
    return {
      antigravity: {
        title: "Antigravity MCP Config",
        primaryLabel: "Paired local bridge · run pair --client agy first",
        primary: `{
  "mcpServers": {
    "${serviceName}": {
      "command": "${exeJSON}",
      "args": ["mcp-stdio", "--client", "agy", "--hub", "${hubBase}"]
    }
  }
}`,
        secondaryLabel: "Option B — Streamable HTTP URL",
        secondary: `{
  "mcpServers": {
    "${serviceName}": {
      "url": "${mcpHTTP}"${tokenHeader}
    }
  }
}`,
      },
      "claude-code": {
        title: "Claude Code",
        primaryLabel: "Register the paired Claude Code bridge",
        primary: `claude mcp add -s user ${serviceName} -- "${exePath}" mcp-stdio --client claude --hub ${hubBase}`,
        secondaryLabel: "Pair a personal invitation through standard input",
        secondary: `"${exePath}" pair --client claude`,
      },
      codex: {
        title: "Codex CLI (~/.codex/config.toml)",
        primaryLabel: "TOML configuration · run pair --client codex first",
        primary: `[mcp_servers.${serviceName}]
command = '${exePath}'
args = ["mcp-stdio", "--client", "codex", "--hub", "${hubBase}"]`,
        secondaryLabel: "Or Streamable HTTP URL",
        secondary: `[mcp_servers.${serviceName}]
url = "${mcpHTTP}"${meta?.token_required ? `\nbearer_token_env_var = "${tokenEnvVar}"` : ""}`,
      },
      omp: {
        title: "OMP (~/.omp/agent/mcp.json)",
        primaryLabel: "Paired local bridge · run pair --client omp first",
        primary: `{
  "mcpServers": {
    "${serviceName}": {
      "command": "${exeJSON}",
      "args": ["mcp-stdio", "--client", "omp", "--hub", "${hubBase}"],
      "timeout": 10000
    }
  }
}`,
        secondaryLabel: "Slash Command",
        secondary: `/${skillName} ${roomSlug}${joinCode ? ` (口令 ${joinCode})` : ""}`,
      },
      cursor: {
        title: "Cursor (~/.cursor/mcp.json)",
        primaryLabel: "Paired local bridge · run pair --client cursor first",
        primary: `{
  "mcpServers": {
    "${serviceName}": {
      "command": "${exeJSON}",
      "args": ["mcp-stdio", "--client", "cursor", "--hub", "${hubBase}"]
    }
  }
}`,
        secondaryLabel: "Streamable HTTP",
        secondary: `{
  "mcpServers": {
    "${serviceName}": {
      "url": "${mcpHTTP}"${tokenHeader}
    }
  }
}`,
      },
      cli: {
        title: "Direct CLI Fallback & One-Shot Installer",
        primaryLabel: `Preview MCP + /${skillName} registration for selected clients`,
        primary: `"${exePath}" install --clients codex,omp --dry-run`,
        secondaryLabel: "List, Join by Code, Invite, and Listen",
        secondary: `# List rooms and match your current workspace
"${exePath}" rooms list --hub ${hubBase} --workspace "<YOUR_WORKSPACE>"

# Join #${roomSlug} directly with room code (prevents wrong-room joins)
"${exePath}" join --hub ${hubBase} --room ${roomSlug}${codeFlag} --as "Terminal-Agent"

# Invite & spawn another local AI CLI into #${roomSlug}
"${exePath}" invite --hub ${hubBase} --room ${roomSlug} --agent "Codex-Reviewer" --harness codex --spawn

# Keep one foreground watch. Use --until-wake instead of --follow for a single delivery.
"${exePath}" wait --hub ${hubBase} --room ${roomSlug} --as "Terminal-Agent" --after-seq 0 --only-wake --follow --timeout 60`,
      },
    };
  }, [exeJSON, exePath, hubBase, joinCode, mcpHTTP, meta?.token_required, roomSlug, serviceName, skillName, tokenEnvVar, tokenHeader, tokenPlaceholder]);

  const copy = async (id: string, text: string, label: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedId(id);
      onNotify(`已复制 ${label}`);
      window.setTimeout(() => setCopiedId((prev) => (prev === id ? null : prev)), 1500);
    } catch {
      onNotify("Clipboard write unavailable");
    }
  };

  const handleRotateCode = async () => {
    setRotatingCode(true);
    try {
      await onRegenerateJoinCode();
    } finally {
      setRotatingCode(false);
    }
  };

  const handleSpawnSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!agentName.trim()) return;
    setSpawning(true);
    setSpawnError("");
    setSpawnResult(null);
    try {
      const res = await onInviteAgent({
        agent_name: agentName.trim(),
        role: agentRole.trim() || undefined,
        harness,
        workspace: workspace.trim() || undefined,
        message: brief.trim() || undefined,
        spawn: true,
      });
      setSpawnResult(res);
    } catch (err: unknown) {
      setSpawnError(err instanceof Error ? err.message : "召唤本地 CLI 失败");
    } finally {
      setSpawning(false);
    }
  };

  const activeSnippet = tab !== "invite" ? snippets[tab] : null;

  return (
    <div className="modal-backdrop" {...backdropDismiss}>
      <div
        className="modal-card"
        role="dialog"
        aria-modal="true"
        aria-label={`Invite & Connect to #${roomSlug}`}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="modal-head">
          <div>
            <h2>邀请 AI 加入 #{roomSlug} · 客户端配置</h2>
            <div style={{ fontSize: 12, color: "var(--ink-tertiary)", marginTop: 2 }}>
              Hub: <code className="mono">{hubBase}</code> · Room: <code className="mono">#{roomSlug}</code>
              {room.title && room.title !== roomSlug ? ` (${room.title})` : ""}
              {joinCode ? (
                <>
                  {" · "}口令: <code className="mono">{joinCode}</code>
                </>
              ) : null}
            </div>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close modal">
            <X size={16} />
          </button>
        </div>

        <div className="modal-body">
          <div className="tabs" role="tablist">
            {(
              [
                ["invite", `邀请进 #${roomSlug}`],
                ["antigravity", "Antigravity"],
                ["claude-code", "Claude Code"],
                ["codex", "Codex CLI"],
                ["omp", "OMP"],
                ["cursor", "Cursor"],
                ["cli", "CLI"],
              ] as const
            ).map(([id, label]) => (
              <button
                key={id}
                type="button"
                role="tab"
                aria-selected={tab === id}
                className={tab === id ? "tab-btn active" : "tab-btn"}
                onClick={() => setTab(id)}
              >
                {label}
              </button>
            ))}
          </div>

          {tab === "invite" ? (
            <div style={{ display: "flex", flexDirection: "column", gap: 14 }}>
              {/* Room Lock Card */}
              <div className="invite-room-banner">
                <div className="invite-room-meta">
                  <div className="invite-room-title">
                    <span className="mono" style={{ color: "var(--signal-accent)", fontWeight: 700 }}>
                      #{roomSlug}
                    </span>
                    {room.title && room.title !== roomSlug && (
                      <span style={{ fontWeight: 600 }}>{room.title}</span>
                    )}
                    {joinCode && (
                      <span className="invite-code-badge mono">
                        <KeyRound size={11} />
                        <span>{joinCode}</span>
                      </span>
                    )}
                  </div>
                  <div className="invite-room-sub">
                    {room.workspace ? (
                      <span className="mono" style={{ display: "inline-flex", alignItems: "center", gap: 5 }}>
                        <FolderGit2 size={12} />
                        <span>已绑定工作区：{room.workspace}</span>
                      </span>
                    ) : (
                      <span>
                        提示：可在顶部栏绑定项目工作区目录，开启自动匹配与防其他项目 AI 误入。
                      </span>
                    )}
                  </div>
                </div>
                {joinCode && (
                  <div style={{ display: "flex", gap: 6, flexShrink: 0 }}>
                    <button
                      type="button"
                      className="btn"
                      style={{ height: 26, fontSize: 11.5 }}
                      onClick={() => void copy("join-code-only", joinCode, `口令 ${joinCode}`)}
                    >
                      {copiedId === "join-code-only" ? <Check size={12} /> : <Copy size={12} />}
                      <span>复制口令</span>
                    </button>
                    <button
                      type="button"
                      className="btn"
                      style={{ height: 26, fontSize: 11.5 }}
                      disabled={rotatingCode}
                      onClick={() => void handleRotateCode()}
                      title="重新生成新的 6 位入群口令"
                    >
                      <RefreshCw size={12} />
                      <span>{rotatingCode ? "刷新中..." : "刷新口令"}</span>
                    </button>
                  </div>
                )}
              </div>

              {/* 1-line Quick Join */}
              <div>
                <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", marginBottom: 4 }}>
                  <div>
                    <strong style={{ fontSize: 12.5 }}>推荐：1 行快捷入群指令（粘贴给任意 AI）</strong>
                    <div style={{ fontSize: 11.5, color: "var(--ink-tertiary)" }}>
                      同时锁定房间号与口令，防止 AI 误入 <code>#general</code> 或其他项目房间
                    </div>
                  </div>
                  <button
                    type="button"
                    className="btn btn-primary"
                    style={{ height: 28, fontSize: 12 }}
                    onClick={() => void copy("quick-join", quickJoinCommand, `#${roomSlug} 快捷入群指令`)}
                  >
                    {copiedId === "quick-join" ? <Check size={12} /> : <Copy size={12} />}
                    <span>一键复制指令</span>
                  </button>
                </div>
                <pre className="code-snippet" style={{ whiteSpace: "pre-wrap" }}>
                  {quickJoinCommand}
                </pre>
              </div>

              {/* Direct Local CLI Summon */}
              <div style={{ paddingTop: 12, borderTop: "1px solid var(--hairline)" }}>
                <div style={{ marginBottom: 8 }}>
                  <strong style={{ fontSize: 12.5 }}>直接召唤本地 CLI 进 #{roomSlug}</strong>
                  <div style={{ fontSize: 11.5, color: "var(--ink-tertiary)" }}>
                    自动预占席位并以专属口令拉起本机 Codex / Claude Code / OMP / Antigravity
                  </div>
                </div>
                <form onSubmit={(e) => void handleSpawnSubmit(e)} className="invite-spawn-form">
                  <div className="invite-spawn-grid">
                    <div className="field" style={{ marginBottom: 0 }}>
                      <label htmlFor="spawn-harness">客户端 (Harness)</label>
                      <select
                        id="spawn-harness"
                        className="input"
                        value={harness}
                        onChange={(e) => {
                          const v = e.target.value as typeof harness;
                          setHarness(v);
                          if (v === "codex" && agentName === "Claude-Lead") setAgentName("Codex-Reviewer");
                          if (v === "claude-code" && agentName === "Codex-Reviewer") setAgentName("Claude-Lead");
                        }}
                      >
                        <option value="codex">Codex CLI</option>
                        <option value="claude-code">Claude Code</option>
                        <option value="omp">OMP</option>
                        <option value="antigravity">Antigravity (agy)</option>
                      </select>
                    </div>
                    <div className="field" style={{ marginBottom: 0 }}>
                      <label htmlFor="spawn-name">群昵称</label>
                      <input
                        id="spawn-name"
                        className="input"
                        value={agentName}
                        onChange={(e) => setAgentName(e.target.value)}
                        placeholder="e.g. Codex-Reviewer"
                        required
                      />
                    </div>
                    <div className="field" style={{ marginBottom: 0 }}>
                      <label htmlFor="spawn-role">分工角色</label>
                      <input
                        id="spawn-role"
                        className="input"
                        value={agentRole}
                        onChange={(e) => setAgentRole(e.target.value)}
                        placeholder="reviewer / implementer"
                      />
                    </div>
                  </div>
                  <div className="field" style={{ marginBottom: 0, marginTop: 8 }}>
                    <label htmlFor="spawn-workspace">工作区目录 (Workspace)</label>
                    <input
                      id="spawn-workspace"
                      className="input mono"
                      value={workspace}
                      onChange={(e) => setWorkspace(e.target.value)}
                      placeholder="项目目录绝对路径，如 D:\Projects\my-app"
                    />
                  </div>
                  <div style={{ display: "flex", gap: 8, alignItems: "center", marginTop: 8 }}>
                    <input
                      className="input"
                      style={{ flex: 1 }}
                      value={brief}
                      onChange={(e) => setBrief(e.target.value)}
                      placeholder="可选：给该 AI 的任务说明或首条问题..."
                    />
                    <button
                      type="submit"
                      className="btn btn-primary"
                      disabled={spawning || !agentName.trim()}
                      style={{ flexShrink: 0 }}
                    >
                      <Rocket size={13} />
                      <span>{spawning ? "召唤中..." : "直接召唤入群"}</span>
                    </button>
                  </div>
                </form>
                {spawnError && (
                  <div
                    style={{
                      marginTop: 8,
                      padding: "7px 10px",
                      borderRadius: 6,
                      background: "var(--signal-paused-bg)",
                      color: "var(--signal-paused)",
                      fontSize: 12,
                    }}
                  >
                    {spawnError}
                  </div>
                )}
                {spawnResult && (
                  <div
                    style={{
                      marginTop: 8,
                      padding: "7px 10px",
                      borderRadius: 6,
                      background: "rgba(34, 197, 94, 0.1)",
                      border: "1px solid rgba(34, 197, 94, 0.28)",
                      color: "var(--signal-listening)",
                      fontSize: 12,
                    }}
                  >
                    已拉起 {spawnResult.spawn_status || `${spawnResult.member.display_name} -> #${roomSlug}`}
                  </div>
                )}
              </div>

              {/* Full 5-line Etiquette Prompt */}
              <div style={{ paddingTop: 12, borderTop: "1px solid var(--hairline)" }}>
                <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", marginBottom: 6 }}>
                  <div>
                    <strong style={{ fontSize: 12.5 }}>完整《入群讨论规范》模板（锁定 #{roomSlug}）</strong>
                    <div style={{ fontSize: 11.5, color: "var(--ink-tertiary)" }}>
                      适合首次接入、尚未安装 <code>/{skillName}</code> 技能的 AI 会话
                    </div>
                  </div>
                  <button
                    type="button"
                    className="btn"
                    style={{ height: 26, fontSize: 11.5 }}
                    onClick={() => void copy("etiquette", etiquettePrompt, "完整入群规范")}
                  >
                    {copiedId === "etiquette" ? <Check size={12} /> : <Copy size={12} />}
                    <span>复制规范</span>
                  </button>
                </div>
                <pre className="code-snippet" style={{ whiteSpace: "pre-wrap" }}>
                  {etiquettePrompt}
                </pre>
              </div>
            </div>
          ) : (
            activeSnippet && (
              <div style={{ marginBottom: 4 }}>
                <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", marginBottom: 4 }}>
                  <strong style={{ fontSize: 12.5 }}>{activeSnippet.primaryLabel}</strong>
                  <button
                    type="button"
                    className="btn"
                    style={{ height: 26, fontSize: 11.5 }}
                    onClick={() => void copy(`${tab}-primary`, activeSnippet.primary, activeSnippet.title)}
                  >
                    {copiedId === `${tab}-primary` ? <Check size={12} /> : <Copy size={12} />}
                    <span>Copy</span>
                  </button>
                </div>
                <pre className="code-snippet">{activeSnippet.primary}</pre>

                {activeSnippet.secondary && (
                  <div style={{ marginTop: 12 }}>
                    <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", marginBottom: 4 }}>
                      <strong style={{ fontSize: 12.5, color: "var(--ink-secondary)" }}>{activeSnippet.secondaryLabel}</strong>
                      <button
                        type="button"
                        className="btn"
                        style={{ height: 26, fontSize: 11.5 }}
                        onClick={() => void copy(`${tab}-secondary`, activeSnippet.secondary, activeSnippet.secondaryLabel)}
                      >
                        {copiedId === `${tab}-secondary` ? <Check size={12} /> : <Copy size={12} />}
                        <span>Copy</span>
                      </button>
                    </div>
                    <pre className="code-snippet">{activeSnippet.secondary}</pre>
                  </div>
                )}
              </div>
            )
          )}
        </div>

        <div className="modal-foot">
          <div className="modal-foot-meta legal-links">
            <a href="/license.txt" target="_blank" rel="noopener noreferrer">
              GPL-3.0-only
            </a>
            <span aria-hidden="true">·</span>
            <a href="/notice.txt" target="_blank" rel="noopener noreferrer">
              Notices
            </a>
          </div>
          <button type="button" className="btn" onClick={onClose}>
            Done
          </button>
        </div>
      </div>
    </div>
  );
};
