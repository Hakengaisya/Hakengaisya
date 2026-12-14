import React, { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  ArrowDown,
  ArrowUp,
  AtSign,
  Check,
  CheckCheck,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  ClipboardList,
  Copy,
  CornerUpLeft,
  Download,
  ExternalLink,
  Eye,
  FastForward,
  File as FileIcon,
  FileArchive,
  FileText,
  Film,
  GitCommitHorizontal,
  MessageSquarePlus,
  Music,
  Pencil,
  Undo2,
  X,
} from "lucide-react";
import {
  type Attachment,
  type Message,
  type Question,
  type QuestionItemAnswer,
  type Room,
  type ThemeMode,
  formatBytes,
  getClientVisual,
} from "../types/domain";
import { MarkdownRenderer } from "./MarkdownRenderer";
import type { Author } from "../timeline";
import { mentionIndex, type MentionIndex } from "../mentions";
import { QuestionCard } from "./QuestionCard";
import { DeliveryApproval } from "./DeliveryApproval";
import { useBackdropDismiss } from "../hooks/useBackdropDismiss";

import { Welcome } from "./Welcome";
import { initials } from "./Workspace";
import { FileSource } from "./FileSource";
import { getStoredToken } from "../api/client";
interface MessageListProps {
  decisionSeq?:number;
  clearDecision:(value:undefined)=>void;
  owner: boolean;
  onWork: () => void;
  room: Pick<Room, "slug" | "title" | "topic" | "archived" | "min_role" | "feed">;
  messages: Message[];
  members: readonly Author[];
  openQuestions: Question[];
  onlyDecisions: boolean;
  searchQuery: string;
  searching: boolean;
  hasOlderMessages: boolean;
  loadingOlder: boolean;
  humanMentions: Message[];
  unreadMentions: Message[];
  mentionReplayNonce: number;
  theme: ThemeMode;
  onLoadOlderMessages: () => Promise<number>;
  onEnsureSeqLoaded: (seq: number) => Promise<boolean>;
  onAckMentionSeq: (seq: number) => void;
  onReply: (msg: Message) => void;
  onToggleDecision: (msg: Message) => Promise<void>;
  onEditMessage: (msg: Message, content: string) => Promise<void>;
  onRecallMessage: (msg: Message) => Promise<void>;
  onAnswerQuestion: (questionId: string, answers: QuestionItemAnswer[], note: string) => Promise<void>;
  onCancelQuestion: (questionId: string) => Promise<void>;
  onFilterCommit: (sha: string) => void;
  onClearFilters: () => void;
  onOpenConnect: () => void;
  onNotify: (msg: string) => void;
}

const timeFormat = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit" });
function formatTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return timeFormat.format(d);
}

function reviewBadgeClass(status: string): string {
  switch (status) {
    case "approved":
      return "msg-tag review-approved";
    case "changes_requested":
      return "msg-tag review-changes";
    case "blocked":
      return "msg-tag review-blocked";
    default:
      return "msg-tag review-pending";
  }
}

function extBadge(name: string): string {
  const dot = name.lastIndexOf(".");
  if (dot < 0 || dot === name.length - 1) return "FILE";
  return name
    .slice(dot + 1)
    .toUpperCase()
    .slice(0, 6);
}

const AttachmentFileCard: React.FC<{
  att: Attachment;
  onNotify: (msg: string) => void;
}> = ({ att, onNotify }) => {
  const [previewOpen, setPreviewOpen] = useState(false);
  const [previewText, setPreviewText] = useState<string | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);

  const canInlineText = att.kind === "text" && att.size <= 128 * 1024;

  const toggleTextPreview = async () => {
    if (previewOpen) {
      setPreviewOpen(false);
      return;
    }
    setPreviewOpen(true);
    if (previewText !== null || previewLoading) return;
    setPreviewLoading(true);
    try {
      const resp = await fetch(att.url);
      const txt = await resp.text();
      setPreviewText(txt.length > 24000 ? txt.slice(0, 24000) + "\n… (truncated)" : txt);
    } catch {
      setPreviewText("无法加载文本预览");
    } finally {
      setPreviewLoading(false);
    }
  };

  const copyLocalPath = async () => {
    if (!att.local_path) return;
    try {
      await navigator.clipboard.writeText(att.local_path);
      onNotify(`Copied path for ${att.name}`);
    } catch {
      onNotify("Clipboard write unavailable");
    }
  };

  return (
    <div className="att-file-card">
      <div className="att-file-main">
        <div className="att-file-badge mono">
          {att.kind === "archive" ? (
            <FileArchive size={15} />
          ) : att.kind === "text" || att.kind === "pdf" ? (
            <FileText size={15} />
          ) : (
            <FileIcon size={15} />
          )}
          <span>{extBadge(att.name)}</span>
        </div>
        <div className="att-file-info">
          <div className="att-file-name" title={att.name}>
            {att.name}
          </div>
          <div className="att-file-meta mono">
            {formatBytes(att.size)} · {att.content_type}
          </div>
        </div>
        <div className="att-file-actions">
          {canInlineText && (
            <button
              type="button"
              className="btn"
              style={{ height: 24, fontSize: 11, padding: "0 7px" }}
              onClick={() => void toggleTextPreview()}
            >
              <Eye size={12} />
              <span>{previewOpen ? "收起" : "预览"}</span>
            </button>
          )}
          {att.kind === "pdf" && (
            <a
              className="btn"
              style={{ height: 24, fontSize: 11, padding: "0 7px", textDecoration: "none" }}
              href={att.url}
              target="_blank"
              rel="noopener noreferrer"
            >
              <ExternalLink size={12} />
              <span>打开</span>
            </a>
          )}
          {att.local_path && (
            <button
              type="button"
              className="icon-btn"
              title={`Copy local path for ${att.local_path}`}
              onClick={() => void copyLocalPath()}
            >
              <Copy size={12} />
            </button>
          )}
          <a className="icon-btn" title={`Download ${att.name}`} href={att.url} download={att.name}>
            <Download size={13} />
          </a>
        </div>
      </div>
      {previewOpen && (
        <pre className="att-text-preview mono">{previewLoading ? "Loading..." : (previewText ?? "")}</pre>
      )}
    </div>
  );
};

interface MessageRowProps {
  names: MentionIndex;
  msg: Message;
  displayName: string;
  clientType: string;
  role: string;
  replyTargetAuthor?: string;
  replyTargetPreview?: string;
  isMentionMe: boolean;
  flashed: boolean;
  theme: ThemeMode;
  onReply: (msg: Message) => void;
  onToggleDecision: (msg: Message) => Promise<void>;
  onEditMessage: (msg: Message, content: string) => Promise<void>;
  onRecallMessage: (msg: Message) => Promise<void>;
  onAnswerQuestion: (questionId: string, answers: QuestionItemAnswer[], note: string) => Promise<void>;
  onCancelQuestion: (questionId: string) => Promise<void>;
  onFilterCommit: (sha: string) => void;
  onJumpToSeq: (seq: number) => void;
  onOpenLightbox: (att: Attachment) => void;
  onNotify: (msg: string) => void;
}

const MessageRow: React.FC<MessageRowProps> = React.memo(
  ({
    msg,
    names,
    displayName,
    clientType,
    role,
    replyTargetAuthor,
    replyTargetPreview,
    isMentionMe,
    flashed,
    theme,
    onReply,
    onToggleDecision,
    onEditMessage,
    onRecallMessage,
    onAnswerQuestion,
    onCancelQuestion,
    onFilterCommit,
    onJumpToSeq,
    onOpenLightbox,
    onNotify,
  }) => {
    const [copied, setCopied] = useState(false);
    const [editing, setEditing] = useState(false);
    const [draft, setDraft] = useState("");
    const [savingEdit, setSavingEdit] = useState(false);
    const [confirmingRecall, setConfirmingRecall] = useState(false);
    const [recalling, setRecalling] = useState(false);
    const vis = getClientVisual(clientType, msg.author_is_human);
    const isRecalled = Boolean(msg.recalled_at);
    // Editing and recalling are owner actions here; an invited member key gets read access.
    const canMutate =
      !isRecalled &&
      !getStoredToken().startsWith("hkw_") &&
      !msg.question &&
      !msg.question_id &&
      !msg.no_broadcast_wake &&
      !msg.timeline_hidden &&
      msg.kind !== "system" &&
      msg.kind !== "pass";
    const canEdit = canMutate && msg.author_is_human;

    useEffect(() => {
      if (isRecalled) {
        setEditing(false);
        setConfirmingRecall(false);
      }
    }, [isRecalled]);

    const startEditing = () => {
      setConfirmingRecall(false);
      setDraft(msg.content);
      setEditing(true);
    };

    const saveEdit = async () => {
      if (draft.trim().length === 0 || savingEdit) return;
      setSavingEdit(true);
      try {
        await onEditMessage(msg, draft);
        setEditing(false);
      } catch {
        // The App handler shows the error; the editor stays open for a correction.
      } finally {
        setSavingEdit(false);
      }
    };

    const confirmRecall = async () => {
      if (recalling) return;
      setRecalling(true);
      try {
        await onRecallMessage(msg);
        setConfirmingRecall(false);
        setEditing(false);
      } catch {
        // The App handler shows the error.
      } finally {
        setRecalling(false);
      }
    };

    const copyMarkdown = async () => {
      try {
        await navigator.clipboard.writeText(msg.content);
        setCopied(true);
        onNotify(`Copied message #${msg.seq}`);
        window.setTimeout(() => setCopied(false), 1400);
      } catch {
        onNotify("Clipboard write unavailable");
      }
    };

    if (msg.kind === "system" && msg.no_broadcast_wake && msg.member_id === "feed_" + msg.room_slug) {
      return (
        <article id={`msg-seq-${msg.seq}`} className="work-notice">
          <ClipboardList size={16} />
          <span>{msg.content}</span>
          <time dateTime={msg.created_at} title={new Date(msg.created_at).toLocaleString()}>
            {new Date(msg.created_at).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}
          </time>
        </article>
      );
    }
    if (msg.kind === "pass") {
      return (
        <div id={`msg-seq-${msg.seq}`} className="msg-pass-row">
          <span className="mono tabular" style={{ fontSize: 10.5 }}>
            #{msg.seq}
          </span>
          <FastForward size={12} />
          <span>
            <strong>{displayName}</strong> passed turn — {msg.content}
          </span>
          <span className="mono" style={{ marginLeft: "auto", fontSize: 10.5 }}>
            {formatTime(msg.created_at)}
          </span>
        </div>
      );
    }

    const rowClasses = [
      "msg-row",
      isRecalled ? "is-recalled" : "",
      !isRecalled && msg.kind === "proposal" ? "kind-proposal" : "",
      !isRecalled && msg.is_decision ? "is-decision" : "",
      !isRecalled && isMentionMe ? "is-mention-me" : "",
      flashed ? "flash" : "",
    ]
      .filter(Boolean)
      .join(" ");

    return (
      <article id={`msg-seq-${msg.seq}`} className={rowClasses}>
        <div className="seq-rail tabular">#{String(msg.seq).padStart(3, "0")}</div>

        <div
          className="avatar-badge"
          style={{ width: 32, height: 32, color: vis.color, background: vis.bg }}
          title={vis.label}
        >
          {clientType === "invited" ? initials(displayName) : vis.monogram}
        </div>

        <div className="msg-body">
          <div className="msg-header">
            <span className="msg-author">{displayName}</span>
            <span className={msg.author_is_human ? "msg-tag human" : "msg-tag client"}>
              {clientType === "invited" ? "Member" : vis.label}
            </span>
            {role && !msg.author_is_human && <span className="msg-tag client">{role}</span>}
            {!isRecalled && msg.kind === "proposal" && <span className="msg-tag proposal">Proposal</span>}
            {!isRecalled && msg.is_decision && <span className="msg-tag decision">Decision</span>}
            {!isRecalled && msg.edited_at && (
              <span className="msg-tag edited" title={msg.edited_at}>
                Edited
              </span>
            )}
            {!isRecalled && msg.commit_sha && (
              <button
                type="button"
                className="msg-tag commit mono"
                title={`Filter commit ${msg.commit_sha}`}
                onClick={() => onFilterCommit(msg.commit_sha!)}
              >
                <GitCommitHorizontal size={10} style={{ marginRight: 3, verticalAlign: "middle" }} />
                {msg.commit_sha.slice(0, 10)}
              </button>
            )}
            {!isRecalled && msg.review_status && (
              <span className={reviewBadgeClass(msg.review_status)}>{msg.review_status}</span>
            )}
            <time className="msg-time mono tabular" dateTime={msg.created_at} title={msg.created_at}>
              {formatTime(msg.created_at)}
            </time>
          </div>

          {!isRecalled && msg.reply_to_seq !== undefined && (
            <button type="button" className="reply-quote" onClick={() => onJumpToSeq(msg.reply_to_seq!)}>
              <CornerUpLeft size={11} style={{ flexShrink: 0 }} />
              <span className="mono tabular">#{msg.reply_to_seq}</span>
              {replyTargetPreview !== undefined && (
                <span className="reply-quote-text">
                  {replyTargetAuthor}: {replyTargetPreview}
                </span>
              )}
            </button>
          )}

          {isRecalled ? (
            <div className="msg-recalled">
              {msg.recalled_by && msg.recalled_by !== msg.member_id
                ? "Message recalled by the owner"
                : "Message recalled"}
            </div>
          ) : editing ? (
            <div className="msg-edit-form">
              <textarea
                className="msg-edit-textarea"
                value={draft}
                onChange={(e) => setDraft(e.target.value)}
                onKeyDown={(e) => {
                  if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
                    e.preventDefault();
                    void saveEdit();
                  } else if (e.key === "Escape") {
                    e.preventDefault();
                    setEditing(false);
                  }
                }}
                rows={Math.min(10, Math.max(3, draft.split("\n").length))}
                disabled={savingEdit}
                autoFocus
              />
              <div className="msg-edit-actions">
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={savingEdit || draft.trim().length === 0}
                  onClick={() => void saveEdit()}
                >
                  {savingEdit ? "Saving…" : "Save"}
                </button>
                <button type="button" className="btn btn-ghost" disabled={savingEdit} onClick={() => setEditing(false)}>
                  Cancel
                </button>
                <span className="msg-edit-hint">Ctrl+Enter saves · Esc cancels</span>
              </div>
            </div>
          ) : msg.question?.delivery ? (
            <DeliveryApproval question={msg.question} />
          ) : msg.question ? (
            <fieldset className="question-scope" disabled={!!getStoredToken().startsWith("hkw_")}>
              <QuestionCard
                question={msg.question}
                onSubmitAnswer={onAnswerQuestion}
                onCancelQuestion={onCancelQuestion}
              />
            </fieldset>
          ) : (
            msg.content.trim().length > 0 && <MarkdownRenderer content={msg.content} theme={theme} names={names} recipients={msg.mentions} />
          )}

          {!isRecalled && confirmingRecall && (
            <div className="msg-recall-confirm">
              <span>Recall this message? Its text, attachments and mentions are removed; its number stays.</span>
              <div className="msg-recall-confirm-btns">
                <button
                  type="button"
                  className="btn btn-danger"
                  disabled={recalling}
                  onClick={() => void confirmRecall()}
                >
                  {recalling ? "Recalling…" : "Recall"}
                </button>
                <button
                  type="button"
                  className="btn btn-ghost"
                  disabled={recalling}
                  onClick={() => setConfirmingRecall(false)}
                >
                  Cancel
                </button>
              </div>
            </div>
          )}

          {!isRecalled && msg.attachments && msg.attachments.length > 0 && (
            <div className="msg-attachments">
              {msg.attachments.map((file) => (
                <FileSource key={file.id} file={file}>
                  {(att) => {
                    if (att.kind === "image") {
                      return (
                        <div key={att.id} className="att-image-card">
                          <button
                            type="button"
                            className="att-image-btn"
                            title={`View ${att.name} (${formatBytes(att.size)})`}
                            onClick={() => onOpenLightbox(att)}
                          >
                            <img src={att.url} alt={att.name} loading="lazy" />
                          </button>
                          <div className="att-media-bar">
                            <span className="att-media-name" title={att.name}>
                              {att.name}
                            </span>
                            <span className="att-media-size mono">{formatBytes(att.size)}</span>
                            {att.local_path && (
                              <button
                                type="button"
                                className="icon-btn"
                                style={{ width: 22, height: 22 }}
                                title={`Copy local path for ${att.local_path}`}
                                onClick={() => {
                                  void navigator.clipboard.writeText(att.local_path!).then(
                                    () => onNotify(`Copied path for ${att.name}`),
                                    () => onNotify("Clipboard write unavailable"),
                                  );
                                }}
                              >
                                <Copy size={11} />
                              </button>
                            )}
                            <a
                              className="icon-btn"
                              style={{ width: 22, height: 22 }}
                              title={`Download ${att.name}`}
                              href={att.url}
                              download={att.name}
                            >
                              <Download size={12} />
                            </a>
                          </div>
                        </div>
                      );
                    }
                    if (att.kind === "video") {
                      return (
                        <div key={att.id} className="att-media-card">
                          <video className="att-video" controls preload="metadata" src={att.url} />
                          <div className="att-media-bar">
                            <Film size={12} style={{ flexShrink: 0 }} />
                            <span className="att-media-name" title={att.name}>
                              {att.name}
                            </span>
                            <span className="att-media-size mono">{formatBytes(att.size)}</span>
                            <a
                              className="icon-btn"
                              style={{ width: 22, height: 22 }}
                              title={`Download ${att.name}`}
                              href={att.url}
                              download={att.name}
                            >
                              <Download size={12} />
                            </a>
                          </div>
                        </div>
                      );
                    }
                    if (att.kind === "audio") {
                      return (
                        <div key={att.id} className="att-media-card att-audio-card">
                          <div className="att-media-bar" style={{ marginBottom: 6 }}>
                            <Music size={12} style={{ flexShrink: 0 }} />
                            <span className="att-media-name" title={att.name}>
                              {att.name}
                            </span>
                            <span className="att-media-size mono">{formatBytes(att.size)}</span>
                            <a
                              className="icon-btn"
                              style={{ width: 22, height: 22 }}
                              title={`Download ${att.name}`}
                              href={att.url}
                              download={att.name}
                            >
                              <Download size={12} />
                            </a>
                          </div>
                          <audio className="att-audio" controls preload="metadata" src={att.url} />
                        </div>
                      );
                    }
                    return <AttachmentFileCard key={att.id} att={att} onNotify={onNotify} />;
                  }}
                </FileSource>
              ))}
            </div>
          )}
        </div>

        {!isRecalled && (
          <div className="msg-actions">
            <button
              type="button"
              className="icon-btn"
              title={`Reply to #${msg.seq}`}
              aria-label={`Reply to message #${msg.seq}`}
              onClick={() => onReply(msg)}
            >
              <CornerUpLeft size={14} />
            </button>
            <button
              type="button"
              className="icon-btn"
              title={msg.is_decision ? "Unmark Decision" : "Mark as Decision"}
              aria-label={msg.is_decision ? "Unmark Decision" : "Mark as Decision"}
              onClick={() => void onToggleDecision(msg)}
            >
              <CheckCircle2 size={14} color={msg.is_decision ? "var(--signal-decision)" : undefined} />
            </button>
            {canEdit && (
              <button
                type="button"
                className="icon-btn"
                title={`Edit #${msg.seq}`}
                aria-label={`Edit message #${msg.seq}`}
                onClick={startEditing}
              >
                <Pencil size={14} />
              </button>
            )}
            {canMutate && (
              <button
                type="button"
                className="icon-btn"
                title={`Recall #${msg.seq}`}
                aria-label={`Recall message #${msg.seq}`}
                onClick={() => {
                  setEditing(false);
                  setConfirmingRecall((prev) => !prev);
                }}
              >
                <Undo2 size={14} />
              </button>
            )}
            <button
              type="button"
              className="icon-btn"
              title="Copy Markdown"
              aria-label="Copy message Markdown"
              onClick={() => void copyMarkdown()}
            >
              {copied ? <Check size={14} /> : <Copy size={14} />}
            </button>
          </div>
        )}
      </article>
    );
  },
);

export const MessageList: React.FC<MessageListProps> = React.memo(
  ({
    room,
    messages,
    members,
    openQuestions: openQuestionsProp,
    onlyDecisions,
    searchQuery,
    searching,
    hasOlderMessages,
    loadingOlder,
    humanMentions,
    unreadMentions,
    mentionReplayNonce,
    theme,
    onLoadOlderMessages,
    onEnsureSeqLoaded,
    onAckMentionSeq,
    onReply,
    onToggleDecision,
    onEditMessage,
    onRecallMessage,
    onAnswerQuestion,
    onCancelQuestion,
    onFilterCommit,
    onClearFilters,
    onOpenConnect,
    owner,
    onWork,
    decisionSeq,
    clearDecision,
    onNotify,
  }) => {
    const scrollRef = useRef<HTMLDivElement | null>(null);
    const pinnedRef = useRef(true);
    const prependAnchorRef = useRef<{ first: number; offset: number } | null>(null);
    const [firstRendered, setFirstRendered] = useState<number | null>(null);
    const [pendingJump, setPendingJump] = useState<{ seq: number } | null>(null);
    const jumpRequest = useRef(0);
    const [pinnedBottom, setPinnedBottom] = useState(true);
    const [flashSeq, setFlashSeq] = useState<number | null>(null);
    const [lightboxAtt, setLightboxAtt] = useState<Attachment | null>(null);
    const lightboxBackdropDismiss = useBackdropDismiss(() => setLightboxAtt(null));
    const [playbackQueue, setPlaybackQueue] = useState<number[]>([]);
    const [playbackIdx, setPlaybackIdx] = useState(0);
    const lastReplayNonceRef = useRef(mentionReplayNonce);

    useEffect(() => {
      if (!lightboxAtt) return;
      const onKey = (e: KeyboardEvent) => {
        if (e.key === "Escape") setLightboxAtt(null);
      };
      window.addEventListener("keydown", onKey);
      return () => window.removeEventListener("keydown", onKey);
    }, [lightboxAtt]);

    const names = useMemo(() => mentionIndex(members), [members]);
    const memberMetaById = useMemo(() => {
      const map = new Map<string, { displayName: string; clientType: string; role: string }>();
      for (const m of members) {
        map.set(m.member_id, {
          displayName: m.display_name,
          clientType: m.client_type,
          role: m.role,
        });
      }
      return map;
    }, [members]);

    const messageBySeq = useMemo(() => {
      const map = new Map<number, Message>();
      for (const m of messages) {
        map.set(m.seq, m);
      }
      return map;
    }, [messages]);

    const [openQListExpanded, setOpenQListExpanded] = useState(false);

    const trimmedQuery = searchQuery.trim();
    const isFiltered = onlyDecisions || trimmedQuery.length > 0;

    // Answer receipts stay deliverable to waiting agents but are shown on the original question card.
    const visibleMessages = useMemo(() => {
      const base = messages.filter((m) => !m.timeline_hidden);
      if (!onlyDecisions) return base;
      return base.filter((m) => m.is_decision);
    }, [messages, onlyDecisions]);

    // Paint the newest rows first. Expand toward older messages without evicting focused rows.
    const count = visibleMessages.length;
    const windowStart = useMemo(() => {
      if (isFiltered || firstRendered === 0) return 0;
      if (firstRendered === null) return Math.max(0, count - 28);
      return Math.max(0, visibleMessages.findIndex((msg) => msg.seq >= firstRendered));
    }, [count, visibleMessages, isFiltered, firstRendered]);
    const rendered = useMemo(() => visibleMessages.slice(windowStart), [visibleMessages, windowStart]);
    const oldest = rendered[0]?.seq;
    const newest = rendered.at(-1)?.seq;

    useLayoutEffect(() => {
      if (oldest && firstRendered === null && !isFiltered) setFirstRendered(windowStart ? oldest : 0);
    }, [oldest, firstRendered, windowStart, isFiltered]);

    const openQuestions = useMemo(() => {
      const byId = new Map<string, Question>();
      for (const q of openQuestionsProp) {
        if (q.status === "open") {
          byId.set(q.id, q);
        }
      }
      for (const m of messages) {
        if (m.question) {
          if (m.question.status === "open") {
            byId.set(m.question.id, m.question);
          } else {
            byId.delete(m.question.id);
          }
        }
      }
      return Array.from(byId.values()).sort((a, b) => a.message_seq - b.message_seq);
    }, [openQuestionsProp, messages]);

    useEffect(() => {
      setOpenQListExpanded(false);
    }, [room.slug]);

    useEffect(() => {
      if (openQuestions.length <= 1) {
        setOpenQListExpanded(false);
      }
    }, [openQuestions.length]);

    const humanMentionSeqSet = useMemo(() => {
      const s = new Set<number>();
      for (const m of humanMentions) s.add(m.seq);
      return s;
    }, [humanMentions]);

    // A new message can arrive while the reader is loading older history.
    const saveAnchor = useCallback(() => {
      const el = scrollRef.current;
      const first = oldest && document.getElementById("msg-seq-" + oldest);
      if (el && first) {
        prependAnchorRef.current = { first: oldest, offset: first.getBoundingClientRect().top };
      }
    }, [oldest]);

    useLayoutEffect(() => {
      const el = scrollRef.current;
      if (!el || isFiltered) return;
      const anchor = prependAnchorRef.current;
      if (anchor && oldest !== undefined && oldest < anchor.first) {
        const first = document.getElementById("msg-seq-" + anchor.first);
        if (first && !pinnedRef.current) el.scrollTop += first.getBoundingClientRect().top - anchor.offset;
        prependAnchorRef.current = null;
      }
      if (pinnedRef.current) el.scrollTop = el.scrollHeight;
    }, [oldest, newest, isFiltered]);

    const revealEarlier = useCallback(() => {
      saveAnchor();
      setFirstRendered(visibleMessages[Math.max(0, windowStart - 32)]?.seq ?? 0);
    }, [visibleMessages, windowStart, saveAnchor]);

    const handleScroll = useCallback(() => {
      const el = scrollRef.current;
      if (!el) return;
      const distFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
      const nextPinned = distFromBottom < 80;
      if (!nextPinned && el.scrollTop < 480 && windowStart && !prependAnchorRef.current) revealEarlier();
      if (nextPinned !== pinnedRef.current) {
        pinnedRef.current = nextPinned;
        setPinnedBottom(nextPinned);
      }
    }, [revealEarlier, windowStart]);

    const jumpToSeq = useCallback(
      (seq: number) => {
        const request = ++jumpRequest.current;
        if (isFiltered && !document.getElementById("msg-seq-" + seq)) {
          setPendingJump(null);
          onNotify("Clear the filter to show the linked message.");
          return;
        }
        const reveal = () => {
          if (request !== jumpRequest.current || !scrollRef.current) return;
          pinnedRef.current = false;
          setPinnedBottom(false);
          prependAnchorRef.current = null;
          setFirstRendered((first) => (first === null || seq < first ? Math.max(0, seq - 8) : first));
          setPendingJump({ seq });
        };
        if (document.getElementById("msg-seq-" + seq)) reveal();
        else void onEnsureSeqLoaded(seq).then((loaded) => {
          if (loaded) reveal();
          else if (request === jumpRequest.current && scrollRef.current) onNotify("The linked message is unavailable.");
        }).catch(() => onNotify("Could not load the message. Try again."));
      },
      [isFiltered, onEnsureSeqLoaded, onNotify],
    );

    useEffect(() => {
      if (!decisionSeq) return;
      jumpToSeq(decisionSeq);
      clearDecision(undefined);
    },[decisionSeq,jumpToSeq,clearDecision]);

    useLayoutEffect(() => {
      if (!pendingJump) return;
      const { seq } = pendingJump;
      const row = document.getElementById("msg-seq-" + seq);
      if (!row) {
        if (isFiltered || messages.some((m) => m.seq === seq && m.timeline_hidden)) setPendingJump(null);
        return;
      }
      row.scrollIntoView({ behavior: "smooth", block: "center" });
      setFlashSeq(seq);
      setPendingJump(null);
    }, [pendingJump, rendered, messages, isFiltered]);

    useEffect(() => {
      if (flashSeq === null) return;
      const timer = window.setTimeout(() => setFlashSeq(null), 1800);
      return () => window.clearTimeout(timer);
    }, [flashSeq]);

    const handleLoadOlderClick = useCallback(() => {
      pinnedRef.current = false;
      setPinnedBottom(false);
      if (windowStart) {
        revealEarlier();
        return;
      }
      saveAnchor();
      setFirstRendered(0);
      void onLoadOlderMessages().then(
        (added) => {
          if (added === 0) prependAnchorRef.current = null;
        },
        () => { prependAnchorRef.current = null; },
      );
    }, [onLoadOlderMessages, windowStart, saveAnchor, revealEarlier]);

    const startMentionPlayback = useCallback(
      (source: Message[]) => {
        if (source.length === 0) return;
        const queue = source.map((m) => m.seq);
        setPlaybackQueue(queue);
        setPlaybackIdx(0);
        const firstSeq = queue[0]!;
        jumpToSeq(firstSeq);
        onAckMentionSeq(firstSeq);
      },
      [jumpToSeq, onAckMentionSeq],
    );

    // Triggered when user clicks the header @ replay button.
    useEffect(() => {
      if (mentionReplayNonce === lastReplayNonceRef.current) return;
      lastReplayNonceRef.current = mentionReplayNonce;
      const src = unreadMentions.length > 0 ? unreadMentions : humanMentions;
      startMentionPlayback(src);
    }, [mentionReplayNonce, unreadMentions, humanMentions, startMentionPlayback]);

    // Append newly arrived unread mentions to an active playback queue automatically.
    useEffect(() => {
      if (playbackQueue.length === 0 || unreadMentions.length === 0) return;
      const missing = unreadMentions.map((m) => m.seq).filter((seq) => !playbackQueue.includes(seq));
      if (missing.length > 0) {
        setPlaybackQueue((prev) => [...prev, ...missing]);
      }
    }, [unreadMentions, playbackQueue]);

    const stepMention = useCallback(
      (delta: number) => {
        if (playbackQueue.length === 0) return;
        const nextIdx = playbackIdx + delta;
        if (nextIdx >= playbackQueue.length) {
          const lastSeq = playbackQueue[playbackQueue.length - 1];
          if (lastSeq !== undefined) onAckMentionSeq(lastSeq);
          setPlaybackQueue([]);
          setPlaybackIdx(0);
          return;
        }
        if (nextIdx < 0) return;
        setPlaybackIdx(nextIdx);
        const targetSeq = playbackQueue[nextIdx]!;
        jumpToSeq(targetSeq);
        onAckMentionSeq(targetSeq);
      },
      [playbackQueue, playbackIdx, jumpToSeq, onAckMentionSeq],
    );

    const dismissAllMentions = useCallback(() => {
      const latestUnread = unreadMentions[unreadMentions.length - 1]?.seq;
      const latestQueued = playbackQueue[playbackQueue.length - 1];
      const maxSeq = Math.max(latestUnread ?? 0, latestQueued ?? 0);
      if (maxSeq > 0) onAckMentionSeq(maxSeq);
      setPlaybackQueue([]);
      setPlaybackIdx(0);
    }, [unreadMentions, playbackQueue, onAckMentionSeq]);

    const activePlaybackSeq = playbackQueue[playbackIdx];
    const activePlaybackMsg =
      activePlaybackSeq !== undefined ? messageBySeq.get(activePlaybackSeq) : undefined;
    const activePlaybackPreview = activePlaybackMsg
      ? activePlaybackMsg.content.replace(/\s+/g, " ").trim().slice(0, 64)
      : "";

    const scrollToLatest = useCallback(() => {
      const el = scrollRef.current;
      if (el) {
        el.scrollTo({ top: el.scrollHeight, behavior: "smooth" });
      }
      pinnedRef.current = true;
      setPinnedBottom(true);
    }, []);

    return (
      <div className="stream-wrap">
        {openQuestions.length > 0 && (
          <div className="q-banner-wrap" role="region" aria-label="Pending approvals and questionnaires">
            <div className="q-banner">
              <div className="q-banner-info">
                <span className="q-pulse-dot" />
                {openQuestions[0]?.kind === "approval" ? (
                  <CheckCheck size={14} style={{ flexShrink: 0, color: "var(--signal-idle)" }} />
                ) : (
                  <ClipboardList size={14} style={{ flexShrink: 0, color: "var(--signal-idle)" }} />
                )}
                <span className="q-banner-text">
                  <strong>
                    {openQuestions.length === 1
                      ? openQuestions[0]?.kind === "approval"
                        ? "1 pending approval"
                        : "1 unanswered question"
                      : `${openQuestions.length} pending requests`}
                  </strong>
                  {" · "}
                  <span className="mono">#{openQuestions[0]?.message_seq}</span>{" "}
                  {openQuestions[0]?.author_name}：{openQuestions[0]?.title}
                </span>
              </div>
              <div className="q-banner-actions">
                {openQuestions.length > 1 && (
                  <button
                    type="button"
                    className="btn q-banner-toggle"
                    onClick={() => setOpenQListExpanded((v) => !v)}
                    aria-expanded={openQListExpanded}
                  >
                    <span>Show all ({openQuestions.length})</span>
                    {openQListExpanded ? <ChevronUp size={12} /> : <ChevronDown size={12} />}
                  </button>
                )}
                <button
                  type="button"
                  className="btn q-banner-btn"
                  onClick={() => {
                    const target = openQuestions[0];
                    if (target) {
                      setOpenQListExpanded(false);
                      jumpToSeq(target.message_seq);
                    }
                  }}
                >
                  <span>
                    {openQuestions.length > 1
                      ? "Next request"
                      : openQuestions[0]?.kind === "approval"
                        ? "Review"
                        : "Respond"}
                  </span>
                  <ArrowDown size={12} />
                </button>
              </div>
            </div>

            {openQListExpanded && openQuestions.length > 1 && (
              <div className="q-banner-list">
                {openQuestions.map((oq) => {
                  const isApp = oq.kind === "approval";
                  return (
                    <button
                      key={oq.id}
                      type="button"
                      className="q-banner-list-item"
                      onClick={() => {
                        setOpenQListExpanded(false);
                        jumpToSeq(oq.message_seq);
                      }}
                    >
                      <span className="q-banner-list-seq mono">#{oq.message_seq}</span>
                      <span className={isApp ? "q-banner-kind approval" : "q-banner-kind"}>
                        {isApp ? "Approval" : "Question"}
                      </span>
                      <span className="q-banner-list-title">
                        {oq.author_name}：{oq.title}
                      </span>
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        )}
        {isFiltered && (
          <div className="filter-bar">
            <span>
              {searching
                ? `Searching "${trimmedQuery}"...`
                : `Showing ${visibleMessages.length} matching message${visibleMessages.length === 1 ? "" : "s"}${trimmedQuery ? ` for "${trimmedQuery}"` : ""}${onlyDecisions ? " (Decisions only)" : ""}`}
            </span>
            <button
              type="button"
              className="btn"
              style={{ height: 22, fontSize: 11 }}
              onClick={onClearFilters}
            >
              <X size={11} /> Clear filter
            </button>
          </div>
        )}

        <div className="stream-scroll" ref={scrollRef} onScroll={handleScroll}>
          {(hasOlderMessages || windowStart > 0) && !isFiltered && count > 0 && (
            <div className="load-older-bar">
              <button
                type="button"
                className="btn load-older-btn"
                disabled={loadingOlder}
                onClick={handleLoadOlderClick}
              >
                <ChevronUp size={13} />
                <span>
                  {loadingOlder
                    ? "Loading history…"
                    : `Load messages before #${oldest ?? 1}`}
                </span>
              </button>
            </div>
          )}
          {visibleMessages.length === 0 ? (
            isFiltered ? (
              <div className="empty-results">
                <MessageSquarePlus size={28} />
                <h3>{trimmedQuery ? "No matching messages" : "No decisions yet"}</h3>
                <p>
                  {trimmedQuery
                    ? "Try a shorter keyword or commit ID."
                    : owner
                      ? "Mark a message as a decision to keep it here."
                      : "Decisions will appear here."}
                </p>
                <button className="secondary" onClick={onClearFilters}>
                  Back to chat
                </button>
              </div>
            ) : (
              room.feed ? (
                <div className="work-feed-empty">
                  <ClipboardList size={24} />
                  <strong>{room.feed.purpose === "review" ? "No reviews yet" : "No updates yet"}</strong>
                  <p>{room.feed.purpose === "review"
                    ? "Submissions, decisions and requests for changes will appear here."
                    : "Assignments, starts, handoffs and stops will appear here."}</p>
                  {room.feed.source && <button className="secondary" onClick={onWork}>Open source board</button>}
                </div>
              ) : <Welcome room={room} owner={owner} invite={onOpenConnect} work={onWork} />
            )
          ) : (
            rendered.map((m) => {
              const meta = memberMetaById.get(m.member_id);
              const displayName = meta?.displayName ?? m.author_name;
              const replyTarget =
                m.reply_to_seq !== undefined ? messageBySeq.get(m.reply_to_seq) : undefined;
              return (
                <MessageRow
                  key={m.seq}
                  msg={m}
                  names={names}
                  displayName={displayName}
                  clientType={meta?.clientType ?? ""}
                  role={meta?.role ?? ""}
                  replyTargetAuthor={replyTarget?.author_name}
                  replyTargetPreview={
                    replyTarget ? (replyTarget.recalled_at ? "Message recalled" : replyTarget.content.slice(0, 90)) : undefined
                  }
                  isMentionMe={humanMentionSeqSet.has(m.seq)}
                  flashed={flashSeq === m.seq}
                  theme={theme}
                  onReply={onReply}
                  onToggleDecision={onToggleDecision}
                  onEditMessage={onEditMessage}
                  onRecallMessage={onRecallMessage}
                  onAnswerQuestion={onAnswerQuestion}
                  onCancelQuestion={onCancelQuestion}
                  onFilterCommit={onFilterCommit}
                  onJumpToSeq={jumpToSeq}
                  onOpenLightbox={setLightboxAtt}
                  onNotify={onNotify}
                />
              );
            })
          )}
        </div>

        {!isFiltered &&
          (playbackQueue.length > 0 ||
            unreadMentions.length > 0 ||
            (!pinnedBottom && visibleMessages.length > 0)) && (
            <div className="stream-floating-dock">
              {playbackQueue.length > 0 ? (
                <div className="mention-player" role="region" aria-label="Mention playback">
                  <span className="mention-player-badge mono tabular">
                    <AtSign size={12} />
                    <span>
                      {playbackIdx + 1}/{playbackQueue.length}
                    </span>
                  </span>
                  {activePlaybackMsg && (
                    <button
                      type="button"
                      className="mention-player-preview"
                      title="Show current mention"
                      onClick={() => jumpToSeq(activePlaybackMsg.seq)}
                    >
                      <span className="mono">#{activePlaybackMsg.seq}</span>
                      {" · "}
                      <strong>{activePlaybackMsg.author_name}</strong>
                      {activePlaybackPreview ? `：${activePlaybackPreview}` : ""}
                    </button>
                  )}
                  <div className="mention-player-actions">
                    <button
                      type="button"
                      className="icon-btn mention-step-btn"
                      disabled={playbackIdx <= 0}
                      title="Previous mention"
                      aria-label="Previous mention"
                      onClick={() => stepMention(-1)}
                    >
                      <ArrowUp size={13} />
                    </button>
                    <button
                      type="button"
                      className="btn btn-primary mention-next-btn"
                      onClick={() => stepMention(1)}
                    >
                      {playbackIdx + 1 >= playbackQueue.length ? (
                        <>
                          <Check size={12} />
                          <span>Done</span>
                        </>
                      ) : (
                        <>
                          <span>Next</span>
                          <ArrowDown size={12} />
                        </>
                      )}
                    </button>
                    <button
                      type="button"
                      className="icon-btn mention-step-btn"
                      title="Close and mark all as read"
                      aria-label="Dismiss mentions"
                      onClick={dismissAllMentions}
                    >
                      <X size={13} />
                    </button>
                  </div>
                </div>
              ) : unreadMentions.length > 0 ? (
                <div className="mention-pill-wrap" role="region" aria-label="Unread mentions">
                  <button
                    type="button"
                    className="mention-pill-trigger"
                    onClick={() => startMentionPlayback(unreadMentions)}
                  >
                    <AtSign size={13} />
                    <span className="tabular">{unreadMentions.length} mentions · Review</span>
                  </button>
                  <button
                    type="button"
                    className="mention-pill-clear"
                    title="Mark all as read"
                    aria-label="Mark all mentions seen"
                    onClick={dismissAllMentions}
                  >
                    <Check size={12} />
                  </button>
                </div>
              ) : null}

              {!pinnedBottom && visibleMessages.length > 0 && (
                <button type="button" className="jump-latest-inline" onClick={scrollToLatest}>
                  <ArrowDown size={13} />
                  <span>Latest (#{messages[messages.length - 1]?.seq ?? 0})</span>
                </button>
              )}
            </div>
          )}

        {lightboxAtt && (
          <div
            className="lightbox-backdrop"
            role="dialog"
            aria-modal="true"
            aria-label={lightboxAtt.name}
            {...lightboxBackdropDismiss}
          >
            <div className="lightbox-dialog" onClick={(e) => e.stopPropagation()}>
              <div className="lightbox-bar">
                <div style={{ minWidth: 0 }}>
                  <div className="lightbox-title">{lightboxAtt.name}</div>
                  <div className="lightbox-sub mono">
                    {formatBytes(lightboxAtt.size)}
                    {lightboxAtt.local_path ? ` · ${lightboxAtt.local_path}` : ""}
                  </div>
                </div>
                <div style={{ display: "flex", alignItems: "center", gap: 6, flexShrink: 0 }}>
                  {lightboxAtt.local_path && (
                    <button
                      type="button"
                      className="btn"
                      style={{ height: 28, fontSize: 12 }}
                      onClick={() => {
                        void navigator.clipboard.writeText(lightboxAtt.local_path!).then(
                          () => onNotify(`Copied path for ${lightboxAtt.name}`),
                          () => onNotify("Clipboard write unavailable"),
                        );
                      }}
                    >
                      <Copy size={12} />
                      <span>Copy path</span>
                    </button>
                  )}
                  <a
                    className="btn btn-primary"
                    style={{ height: 28, fontSize: 12, textDecoration: "none" }}
                    href={lightboxAtt.url}
                    download={lightboxAtt.name}
                  >
                    <Download size={12} />
                    <span>Download original</span>
                  </a>
                  <button
                    type="button"
                    className="icon-btn"
                    aria-label="Close preview"
                    onClick={() => setLightboxAtt(null)}
                  >
                    <X size={16} />
                  </button>
                </div>
              </div>
              <div className="lightbox-stage">
                <img src={lightboxAtt.url} alt={lightboxAtt.name} />
              </div>
            </div>
          </div>
        )}
      </div>
    );
  },
);
