import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  CornerUpLeft,
  File as FileIcon,
  FileArchive,
  FileText,
  Film,
  GitCompareArrows,
  Loader2,
  Music,
  Paperclip,
  Send,
  X,
} from "lucide-react";
import {
  type Attachment,
  type Member,
  type Message,
  type PostableKind,
  type Room,
  formatBytes,
  getClientVisual,
} from "../types/domain";
import { queryBeforeCursor } from "../mentions";
import { composerHint, replyGuidance } from "../replyMode";
import { turnsExhausted, useMessageCheck } from "./ChannelSafety";

import { FileSource } from "./FileSource";
interface ComposerProps {
  drafts: Map<string, string>;
  owner: boolean;
  worker: boolean;
  room: Room;
  members: Member[];
  replyTo: Message | null;
  sending: boolean;
  uploading: boolean;
  pendingAttachments: Attachment[];
  typingNames: string[];
  workingNames: string[];
  onUploadFiles: (files: File[]) => Promise<void>;
  onRemovePendingAttachment: (id: string) => void;
  onTypingChange: (slug: string, typing: boolean) => void;
  onCancelReply: () => void;
  onSend: (
    content: string,
    kind: PostableKind,
    extra?: { commit_sha?: string; review_status?: string; attachment_ids?: string[] },
  ) => Promise<boolean>;
  onOpenDivergence: () => void;
}

function formatNameList(names: string[]): string {
  return names.length > 2
    ? names.slice(0, 2).join(", ") + " and " + (names.length - 2) + " more"
    : names.join(" and ");
}

interface MentionCandidate {
  handle: string;
  label: string;
  sub: string;
  status?: string;
}

export const Composer: React.FC<ComposerProps> = React.memo(
  ({
    room,
    members,
    replyTo,
    sending,
    uploading,
    pendingAttachments,
    typingNames,
    workingNames,
    onUploadFiles,
    onRemovePendingAttachment,
    onTypingChange,
    onCancelReply,
    onSend,
    onOpenDivergence,
    drafts,
    owner,
    worker,
  }) => {
    const { check, warning } = useMessageCheck();
    const capped = !owner && turnsExhausted(room);
    const guidance = owner ? replyGuidance(room, replyTo, members) : "";
    const [text, setText] = useState(() => drafts.get(room.slug) ?? "");
    useEffect(() => {
      drafts.set(room.slug, text);
    }, [text, room.slug, drafts]);
    const [kind, setKind] = useState<PostableKind>("chat");
    const [showCommitMeta, setShowCommitMeta] = useState(room.channel_type === "review");
    const [commitSHA, setCommitSHA] = useState("");
    const [reviewStatus, setReviewStatus] = useState("");
    const [mentionQuery, setMentionQuery] = useState<string | null>(null);
    const [mentionStart, setMentionStart] = useState<number>(-1);
    const [selectedIdx, setSelectedIdx] = useState(0);
    const textareaRef = useRef<HTMLTextAreaElement | null>(null);
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const typingActiveRef = useRef(false);
    const lastTypingPingRef = useRef(0);
    const typingStopTimerRef = useRef<number | null>(null);

    const stopTypingSignal = () => {
      if (typingStopTimerRef.current !== null) {
        window.clearTimeout(typingStopTimerRef.current);
        typingStopTimerRef.current = null;
      }
      if (typingActiveRef.current) {
        typingActiveRef.current = false;
        lastTypingPingRef.current = 0;
        onTypingChange(room.slug, false);
      }
    };

    const notifyTypingInput = (nextValue: string) => {
      if (!nextValue.trim()) {
        stopTypingSignal();
        return;
      }
      const now = Date.now();
      if (!typingActiveRef.current || now - lastTypingPingRef.current >= 2500) {
        typingActiveRef.current = true;
        lastTypingPingRef.current = now;
        onTypingChange(room.slug, true);
      }
      if (typingStopTimerRef.current !== null) {
        window.clearTimeout(typingStopTimerRef.current);
      }
      typingStopTimerRef.current = window.setTimeout(() => {
        typingStopTimerRef.current = null;
        if (typingActiveRef.current) {
          typingActiveRef.current = false;
          lastTypingPingRef.current = 0;
          onTypingChange(room.slug, false);
        }
      }, 3500);
    };

    useEffect(() => {
      return () => {
        if (typingStopTimerRef.current !== null) {
          window.clearTimeout(typingStopTimerRef.current);
          typingStopTimerRef.current = null;
        }
        if (typingActiveRef.current) {
          typingActiveRef.current = false;
          onTypingChange(room.slug, false);
        }
      };
    }, [room.slug, onTypingChange]);

    useEffect(() => {
      if (replyTo) {
        textareaRef.current?.focus();
      }
    }, [replyTo]);

    // Auto-resize textarea cleanly.
    useEffect(() => {
      const el = textareaRef.current;
      if (!el) return;
      el.style.height = "auto";
      el.style.height = `${Math.min(160, Math.max(24, el.scrollHeight))}px`;
    }, [text]);

    const candidates: MentionCandidate[] = useMemo(() => {
      const list: MentionCandidate[] = [
        { handle: "all", label: "@all", sub: "Notify all agents in this room" },
      ];
      for (const m of members) {
        if (m.is_human || m.removed) continue;
        const vis = getClientVisual(m.client_type, false);
        list.push({
          handle: m.display_name,
          label: `@${m.display_name}`,
          sub: `${m.role || vis.label} · ${m.status}`,
          status: m.status,
        });
      }
      if (mentionQuery === null) return [];
      const q = mentionQuery.toLowerCase();
      return list.filter((c) => c.handle.toLowerCase().includes(q) || c.sub.toLowerCase().includes(q));
    }, [members, mentionQuery]);

    const detectMention = (value: string, cursorPos: number) => {
      const before = value.slice(0, cursorPos);
      const match = queryBeforeCursor(before, members);
      if (match) {
        setMentionStart(match.start);
        setMentionQuery(match.query);
        setSelectedIdx(0);
      } else {
        setMentionStart(-1);
        setMentionQuery(null);
      }
    };

    const applyMention = (candidate: MentionCandidate) => {
      const el = textareaRef.current;
      if (!el || mentionStart < 0) return;
      const cursorPos = el.selectionStart ?? text.length;
      const prefix = text.slice(0, mentionStart);
      const suffix = text.slice(cursorPos);
      const inserted = `@${candidate.handle} `;
      const next = prefix + inserted + suffix;
      setText(next);
      setMentionQuery(null);
      setMentionStart(-1);
      window.requestAnimationFrame(() => {
        if (!el.isConnected || el.value !== next) return;
        const pos = prefix.length + inserted.length;
        el.focus();
        el.setSelectionRange(pos, pos);
      });
    };

    const normalizePastedFile = (file: File, index: number): File => {
      const rawName = (file.name || "").trim();
      if (rawName && rawName.toLowerCase() !== "image.png" && rawName.toLowerCase() !== "blob") {
        return file;
      }
      const extMap: Record<string, string> = {
        "image/png": "png",
        "image/jpeg": "jpg",
        "image/webp": "webp",
        "image/gif": "gif",
        "image/bmp": "bmp",
        "video/mp4": "mp4",
        "video/webm": "webm",
        "audio/mpeg": "mp3",
        "audio/wav": "wav",
        "application/pdf": "pdf",
        "text/plain": "txt",
      };
      const ext = extMap[(file.type || "").toLowerCase()] || "bin";
      const now = new Date();
      const pad = (n: number) => String(n).padStart(2, "0");
      const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;
      const suffix = index > 0 ? `-${index + 1}` : "";
      return new File([file], `paste-${stamp}${suffix}.${ext}`, {
        type: file.type || "application/octet-stream",
      });
    };

    const handlePaste = (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
      const dt = e.clipboardData;
      if (!dt) return;
      const picked: File[] = [];
      if (dt.items && dt.items.length > 0) {
        for (let i = 0; i < dt.items.length; i++) {
          const item = dt.items[i];
          if (item && item.kind === "file") {
            const f = item.getAsFile();
            if (f) picked.push(normalizePastedFile(f, picked.length));
          }
        }
      } else if (dt.files && dt.files.length > 0) {
        for (let i = 0; i < dt.files.length; i++) {
          const f = dt.files[i];
          if (f) picked.push(normalizePastedFile(f, picked.length));
        }
      }
      if (picked.length > 0) {
        const hasPlainText = Boolean(dt.getData("text/plain"));
        if (!hasPlainText) {
          e.preventDefault();
        }
        void onUploadFiles(picked);
      }
    };

    const submit = async () => {
      const trimmed = text.trim();
      if ((!trimmed && pendingAttachments.length === 0) || sending || uploading || capped) return;
      stopTypingSignal();
      if (!(await check(trimmed))) return;
      const sha = commitSHA.trim();
      const rev = reviewStatus.trim();
      const attIDs = pendingAttachments.map((a) => a.id);
      setMentionQuery(null);
      setMentionStart(-1);
      const ok = await onSend(
        trimmed,
        kind,
        sha || rev || attIDs.length > 0
          ? {
              commit_sha: sha || undefined,
              review_status: rev || undefined,
              attachment_ids: attIDs.length > 0 ? attIDs : undefined,
            }
          : undefined,
      );
      if (!ok) return;
      setText("");
      setKind("chat");
      setCommitSHA("");
      setReviewStatus("");
      setShowCommitMeta(room.channel_type === "review");
    };

    const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
      if (e.nativeEvent.isComposing || e.keyCode === 229) return;
      if (mentionQuery !== null && candidates.length > 0) {
        if (e.key === "ArrowDown") {
          e.preventDefault();
          setSelectedIdx((prev) => (prev + 1) % candidates.length);
          return;
        }
        if (e.key === "ArrowUp") {
          e.preventDefault();
          setSelectedIdx((prev) => (prev - 1 + candidates.length) % candidates.length);
          return;
        }
        if (e.key === "Tab" || e.key === "Enter") {
          e.preventDefault();
          const picked = candidates[selectedIdx] ?? candidates[0];
          if (picked) applyMention(picked);
          return;
        }
        if (e.key === "Escape") {
          e.preventDefault();
          setMentionQuery(null);
          return;
        }
      }

      if (e.key === "Enter" && !e.shiftKey) {
        e.preventDefault();
        void submit();
      }
    };

    return (
      <div className="composer-dock">
        {warning}
        <div className="typing-bar" role="status" aria-live="polite">
          {typingNames.length > 0 && (
            <span className="typing-group">
              <span className="typing-dots" aria-hidden="true">
                <span />
                <span />
                <span />
              </span>
              <span>
                {formatNameList(typingNames)} {typingNames.length === 1 ? "is" : "are"} typing…
              </span>
            </span>
          )}
          {workingNames.length > 0 && (
            <span className="typing-group">
              <span className="typing-working-dot" aria-hidden="true" />
              <span>
                {formatNameList(workingNames)} {workingNames.length === 1 ? "is" : "are"} working…
              </span>
            </span>
          )}
        </div>

        {mentionQuery !== null && candidates.length > 0 && (
          <div className="mention-popover" role="listbox" aria-label="Mention suggestions">
            {candidates.map((c, idx) => (
              <button
                key={c.handle}
                type="button"
                role="option"
                aria-selected={idx === selectedIdx}
                className={idx === selectedIdx ? "mention-option selected" : "mention-option"}
                onMouseDown={(e) => {
                  e.preventDefault();
                  applyMention(c);
                }}
              >
                <span className="mono" style={{ fontWeight: 600 }}>
                  {c.label}
                </span>
                <span style={{ fontSize: 11, color: "var(--ink-tertiary)" }}>{c.sub}</span>
              </button>
            ))}
          </div>
        )}

        {replyTo && (
          <div className="reply-banner">
            <div style={{ display: "flex", alignItems: "center", gap: 6, minWidth: 0 }}>
              <CornerUpLeft size={13} color="var(--signal-accent)" />
              <span className="mono">#{replyTo.seq}</span>
              <strong>{replyTo.author_name}:</strong>
              <span
                style={{
                  overflow: "hidden",
                  textOverflow: "ellipsis",
                  whiteSpace: "nowrap",
                  color: "var(--ink-tertiary)",
                }}
              >
                {replyTo.content.slice(0, 100)}
              </span>
            </div>
            <button type="button" className="icon-btn" onClick={onCancelReply} aria-label="Cancel reply">
              <X size={14} />
            </button>
          </div>
        )}

        <div className="composer-toolbar">
          <div className="composer-toolbar-group">
            <div className="segmented" role="group" aria-label="Message kind">
              {(["chat", "proposal", "decision"] as const)
                .filter((k) => !worker || k !== "decision")
                .map((k) => (
                  <button
                    key={k}
                    type="button"
                    className={kind === k ? "active" : ""}
                    onClick={() => setKind(k)}
                  >
                    {k === "chat" ? "Chat" : k === "proposal" ? "Proposal" : "Decision"}
                  </button>
                ))}
            </div>
            <button
              type="button"
              className={showCommitMeta ? "btn btn-active-filter" : "btn"}
              style={{ height: 24, fontSize: 11, padding: "0 7px" }}
              onClick={() => setShowCommitMeta((prev) => !prev)}
              title="Attach Git commit SHA or review status"
            >
              Review
            </button>
            {owner && (
              <button
                type="button"
                className="plain"
                onClick={onOpenDivergence}
                title="Compare proposals"
                aria-label="Compare proposals"
              >
                <GitCompareArrows />
              </button>
            )}
          </div>
          <small>Enter to send</small>
        </div>

        {showCommitMeta && (
          <div style={{ display: "flex", alignItems: "center", gap: 8, marginBottom: 7 }}>
            <input
              type="text"
              className="input mono"
              style={{ width: 170, height: 26, fontSize: 11.5, padding: "2px 8px" }}
              placeholder="Commit SHA (e.g. a1b2c3d4)"
              value={commitSHA}
              onChange={(e) => setCommitSHA(e.target.value)}
              maxLength={64}
            />
            <select
              className="input"
              style={{ width: 175, height: 26, fontSize: 11.5, padding: "2px 6px" }}
              value={reviewStatus}
              onChange={(e) => setReviewStatus(e.target.value)}
            >
              <option value="">Review status (optional)</option>
              <option value="pending">pending</option>
              <option value="approved">approved</option>
              <option value="changes_requested">changes_requested</option>
              <option value="blocked">blocked</option>
            </select>
          </div>
        )}

        {(pendingAttachments.length > 0 || uploading) && (
          <div className="pending-attachments" aria-label="Pending attachments">
            {pendingAttachments.map((att) => (
              <div key={att.id} className="pending-chip" title={`${att.name} (${formatBytes(att.size)})`}>
                {att.kind === "image" ? (
                  <FileSource file={att}>
                    {(f) => <img className="pending-thumb" src={f.url} alt={att.name} />}
                  </FileSource>
                ) : (
                  <span className="pending-icon" aria-hidden="true">
                    {att.kind === "video" ? (
                      <Film size={14} />
                    ) : att.kind === "audio" ? (
                      <Music size={14} />
                    ) : att.kind === "archive" ? (
                      <FileArchive size={14} />
                    ) : att.kind === "text" || att.kind === "pdf" ? (
                      <FileText size={14} />
                    ) : (
                      <FileIcon size={14} />
                    )}
                  </span>
                )}
                <div className="pending-meta">
                  <span className="pending-name">{att.name}</span>
                  <span className="pending-size mono">{formatBytes(att.size)}</span>
                </div>
                <button
                  type="button"
                  className="icon-btn pending-remove"
                  aria-label={`Remove ${att.name}`}
                  title="Remove attachment"
                  onClick={() => onRemovePendingAttachment(att.id)}
                >
                  <X size={12} />
                </button>
              </div>
            ))}
            {uploading && (
              <div className="pending-chip uploading">
                <Loader2 size={14} className="spin-icon" />
                <span className="pending-name">Uploading…</span>
              </div>
            )}
          </div>
        )}

        <input
          ref={fileInputRef}
          type="file"
          multiple
          style={{ display: "none" }}
          onChange={(e) => {
            const picked = Array.from(e.target.files ?? []);
            if (picked.length > 0) {
              void onUploadFiles(picked);
            }
            e.target.value = "";
          }}
        />

        <div className="composer-well">
          <button
            type="button"
            className="icon-btn composer-attach-btn"
            title="Attach files or paste from the clipboard"
            aria-label="Upload files or media"
            disabled={uploading}
            onClick={() => fileInputRef.current?.click()}
          >
            {uploading ? <Loader2 size={16} className="spin-icon" /> : <Paperclip size={16} />}
          </button>
          <textarea
            ref={textareaRef}
            className="composer-textarea"
            rows={1}
            value={text}
            onChange={(e) => {
              setText(e.target.value);
              detectMention(e.target.value, e.target.selectionStart ?? e.target.value.length);
              notifyTypingInput(e.target.value);
            }}
            onPaste={handlePaste}
            onClick={(e) =>
              detectMention(
                e.currentTarget.value,
                e.currentTarget.selectionStart ?? e.currentTarget.value.length,
              )
            }
            onKeyDown={handleKeyDown}
            readOnly={sending}
            aria-label="Message"
            aria-describedby={guidance ? "composer-reply-path" : undefined}
            placeholder={
              (room.channel_type === "announcement" ? "Publish to " : "Message ") +
              room.title +
              "  ·  " +
              (owner ? "@ to mention" : composerHint(room))
            }
          />
          <button
            type="button"
            className="btn btn-primary"
            aria-label="Send message"
            disabled={capped || (!text.trim() && pendingAttachments.length === 0) || sending || uploading}
            onClick={() => void submit()}
          >
            <Send size={16} />
            <span>Send</span>
          </button>
        </div>
        {guidance && (
          <small id="composer-reply-path" style={{ color: "var(--ink-secondary)", fontSize: 12, overflowWrap: "anywhere" }}>
            {!room.paused && text.includes("@") && <strong>@mentions take priority. @all targets all agents. </strong>}
            {guidance}
          </small>
        )}
      </div>
    );
  },
);
