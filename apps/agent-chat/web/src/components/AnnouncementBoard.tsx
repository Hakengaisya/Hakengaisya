import { useEffect, useMemo, useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  LockKeyhole,
  Megaphone,
  MessageSquare,
  Pencil,
  Plus,
  Undo2,
} from "lucide-react";
import { api, request } from "../api/client";
import { mentionIndex } from "../mentions";
import type { Author } from "../timeline";
import type { Message, Room, ThemeMode } from "../types/domain";
import { MarkdownRenderer } from "./MarkdownRenderer";
import { Dialog, initials } from "./Workspace";
import { useMessageCheck } from "./ChannelSafety";
import { FileSource } from "./FileSource";
import { MediaAttachment } from "./MediaAttachment";
import "../styles/announcements.css";

type Props = {
  room: Room;
  owner: boolean;
  name: string;
  publish: boolean;
  messages: Message[];
  authors: readonly Author[];
  theme: ThemeMode;
  older: boolean;
  loading: boolean;
  loadOlder: () => Promise<number>;
  refreshHistory: (slug: string) => void;
  onReceived: (msg: Message) => void;
  onRecall: (msg: Message) => Promise<void>;
  onEdit: (msg: Message, content: string) => Promise<void>;
  drafts: Map<string, string>;
  onRead: (slug: string, seq: number) => void;
  onNotify: (msg: string) => void;
};

const date = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
const stamp = (msg: Message) => date.format(new Date(msg.created_at));
type Compose = { action: "publish" } | { action: "edit" | "recall"; item: Message };

export function AnnouncementBoard({
  room,
  owner,
  name,
  publish,
  messages,
  theme,
  authors,
  older,
  loading,
  loadOlder,
  refreshHistory,
  onReceived,
  onRecall,
  onEdit,
  drafts,
  onRead,
  onNotify,
}: Props) {
  const { check, warning } = useMessageCheck();
  const [open, setOpen] = useState<number>();
  const [compose, setCompose] = useState<Compose>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [comment, setComment] = useState("");
  const [body, setBody] = useState("");
  const [files, setFiles] = useState<File[]>([]);
  const [history, setHistory] = useState<{
    action: "clear" | "restore";
    count: number;
    open_questions: number;
    revision: number;
    latest_seq: number;
  }>();
  const first = messages[0];
  const earlier = older && (room.first_visible_seq === undefined
    ? !room.history_revision
    : !!first && room.first_visible_seq < first.seq);
  const previous = room.previous_messages ?? 0;
  const cleared = room.cleared_messages ?? 0;
  const canManage = owner && !room.archived;

  function reviewHistory(action: "clear" | "restore") {
    setError("");
    setHistory({
      action,
      count: action === "clear" ? previous : cleared,
      open_questions: (action === "clear" ? room.open_question_count : room.cleared_questions) ?? 0,
      revision: room.history_revision ?? 0,
      latest_seq: room.latest_seq,
    });
  }

  async function changeHistory() {
    if (busy || !canManage || !history) return;
    setBusy(true);
    setError("");
    try {
      await request("/api/v1/rooms/" + encodeURIComponent(room.slug) + "/announcement-history", {
        method: "POST",
        body: JSON.stringify(history),
      });
      setHistory(undefined);
      refreshHistory(room.slug);
    } catch (err) {
      setHistory(undefined);
      setError(err instanceof Error ? err.message : "Could not update history.");
      refreshHistory(room.slug);
    } finally {
      setBusy(false);
    }
  }

  const names = useMemo(() => mentionIndex(authors), [authors]);
  const canAct = !room.archived && (owner || !room.paused);
  const canPublish = publish && canAct;
  const canComment = canAct && !!room.comments_enabled;
  const draftKey = (id: number) => "announcement/" + room.slug + "/" + id;
  const { posts, threads, legacy, missingParent } = useMemo(() => {
    const posts: Message[] = [],
      legacy: Message[] = [];
    const threads = new Map<number, Message[]>();
    for (const m of messages) {
      if (m.room_slug !== room.slug || m.kind === "pass" || m.timeline_hidden) continue;
      if (m.announcement === "comment" && m.reply_to_seq) {
        const list = threads.get(m.reply_to_seq) ?? [];
        list.push(m);
        threads.set(m.reply_to_seq, list);
      } else if (m.announcement === "announcement") posts.push(m);
      else legacy.push(m);
    }
    const loaded = new Set(posts.map((m) => m.seq));
    return {
      posts: posts.reverse(),
      threads,
      legacy,
      missingParent: Array.from(threads.keys()).some((id) => !loaded.has(id)),
    };
  }, [messages, room.slug]);
  useEffect(() => {
    if (messages.length) onRead(room.slug, messages[messages.length - 1]!.seq);
  }, [room.slug, messages, onRead]);

  function edit(mode: Compose) {
    setError("");
    setCompose(mode);
    setBody(mode.action === "edit" ? mode.item.content : (drafts.get(draftKey(0)) ?? ""));
    setFiles([]);
  }

  async function send(parent?: number) {
    if (busy || (parent ? !canComment : !canPublish)) return;
    const content = (parent ? comment : body).trim();
    if (!content && !(compose?.action === "publish" && files.length) && compose?.action !== "recall")
      return;
    if (compose?.action !== "recall" && !(await check(content))) return;
    setBusy(true);
    setError("");
    try {
      if (compose?.action === "recall") await onRecall(compose.item);
      else if (compose?.action === "edit") await onEdit(compose.item, content);
      else {
        const attachments = !parent && files.length ? await api.uploadAttachments(room.slug, files) : [];
        const path =
          "/api/v1/rooms/" + encodeURIComponent(room.slug) + (parent ? "/comments" : "/messages");
        const result = await request<{ posted: boolean; message?: Message }>(path, {
          method: "POST",
          body: JSON.stringify({
            as_human: owner,
            author_name: owner ? name : undefined,
            kind: parent ? "comment" : "announcement",
            reply_to_seq: parent,
            content,
            attachment_ids: attachments.map((a) => a.id),
          }),
        });
        if (!result.posted || !result.message) throw new Error("The entry was not saved. Try again.");
        onReceived(result.message);
        drafts.delete(draftKey(parent ?? 0));
        if (parent) setComment("");
        else {
          setBody("");
          setFiles([]);
          document.querySelector(".announcement-stream")?.scrollTo(0, 0);
        }
      }
      setCompose(undefined);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save the entry.");
    } finally {
      setBusy(false);
    }
  }

  const renderBody = (m: Message) =>
    m.recalled_at ? (
      <p className="notice-muted">Recalled by the author or owner</p>
    ) : (
      <>
        <MarkdownRenderer content={m.content} recipients={m.mentions} names={names} theme={theme} />
        {!!m.attachments?.length && (
          <div className="msg-attachments notice-gallery">
            {m.attachments.map((a) => (
              <FileSource key={a.id} file={a}>
                {(file) => (
                  <MediaAttachment file={file} notify={onNotify}
                    fallback={<a className="notice-attachment" href={file.url} download={file.name}>{file.name}</a>} />
                )}
              </FileSource>
            ))}
          </div>
        )}
      </>
    );
  const controls = (m: Message) =>
    owner &&
    canAct &&
    !m.recalled_at && (
      <div className="notice-tools">
        {m.author_is_human && (
          <button
            type="button"
            className="plain"
            aria-label={"Edit #" + m.seq}
            onClick={() => edit({ action: "edit", item: m })}
          >
            <Pencil size={14} />
          </button>
        )}
        <button
          type="button"
          className="plain"
          aria-label={"Recall #" + m.seq}
          onClick={() => edit({ action: "recall", item: m })}
        >
          <Undo2 size={14} />
        </button>
      </div>
    );
  return (
    <section className="bulletins" aria-label="Announcements">
      {warning}
      <header>
        <span>
          {room.comments_enabled ? <MessageSquare size={16} /> : <LockKeyhole size={16} />}
          {room.comments_enabled ? "Comments enabled" : "Comments closed"}
        </span>
        {canPublish && (
          <button
            type="button"
            className="primary"
            disabled={busy}
            onClick={() => edit({ action: "publish" })}
          >
            <Plus /> New announcement
          </button>
        )}
      </header>
      <div className="stream-scroll announcement-stream">
        {posts.length === 0 && !earlier && (
          <section className="notice-empty">
            <Megaphone size={30} />
            <h2>No announcements yet</h2>
            <p>{room.topic || "Published announcements will appear here."}</p>
          </section>
        )}
        {missingParent && earlier && (
          <p className="notice-muted">
            Some comments belong to earlier announcements. Load older posts below to read them.
          </p>
        )}
        {posts.map((post) => {
          const replies = threads.get(post.seq) ?? [];
          const expanded = open === post.seq;
          return (
            <article className="notice-post" key={post.seq} id={"msg-seq-" + post.seq}>
              <header>
                <span className="face">{initials(post.author_name)}</span>
                <div>
                  <strong>{post.author_name}</strong>
                  <small>
                    #{post.seq} · <time dateTime={post.created_at}>{stamp(post)}</time>
                    {post.edited_at ? " · Edited" : ""}
                  </small>
                </div>
                {controls(post)}
              </header>
              {renderBody(post)}
              <button
                type="button"
                className="notice-toggle"
                aria-expanded={expanded}
                disabled={busy}
                onClick={() => {
                  setError("");
                  setOpen(expanded ? undefined : post.seq);
                  setComment(drafts.get(draftKey(post.seq)) ?? "");
                }}
              >
                {expanded ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
                {!canComment || post.recalled_at ? <LockKeyhole size={14} /> : <MessageSquare size={14} />}
                {replies.length} {replies.length === 1 ? "comment" : "comments"}
                {(!room.comments_enabled || post.recalled_at) && " · Closed"}
              </button>
              {expanded && (
                <section className="notice-comments" aria-label={"Comments on #" + post.seq}>
                  {replies.map((reply) => (
                    <div className="notice-reply" key={reply.seq} id={"msg-seq-" + reply.seq}>
                      <header>
                        <strong>{reply.author_name}</strong>
                        <time dateTime={reply.created_at}>{stamp(reply)}</time>
                        {controls(reply)}
                      </header>
                      {renderBody(reply)}
                    </div>
                  ))}
                  {canComment && !post.recalled_at ? (
                    <form
                      onSubmit={(e) => {
                        e.preventDefault();
                        void send(post.seq);
                      }}
                    >
                      <textarea
                        aria-label="Add a comment"
                        rows={2}
                        maxLength={16000}
                        required
                        disabled={busy}
                        value={comment}
                        placeholder="Comment on this announcement"
                        onChange={(e) => {
                          setComment(e.target.value);
                          drafts.set(draftKey(post.seq), e.target.value);
                        }}
                      />
                      <button type="submit" className="secondary" disabled={busy || !comment.trim()}>
                        Post comment
                      </button>
                    </form>
                  ) : (
                    <p className="notice-muted">Comments are closed.</p>
                  )}
                </section>
              )}
            </article>
          );
        })}
        {canManage && (previous > 0 || cleared > 0) && (
          <div className="notice-history-actions">
            {previous > 0 && (
              <button type="button" className="plain" disabled={busy} onClick={() => reviewHistory("clear")}>
                Clear previous messages ({previous})
              </button>
            )}
            {cleared > 0 && (
              <button type="button" className="plain" disabled={busy} onClick={() => reviewHistory("restore")}>
                <Undo2 size={14} /> Restore previous messages ({cleared})
              </button>
            )}
          </div>
        )}
        {legacy.length > 0 && (
          <details className="notice-history">
            <summary>Previous messages ({legacy.length})</summary>
            {legacy.map((m) => (
              <div className="notice-reply" key={m.seq}>
                <header>
                  <strong>{m.author_name}</strong>
                  <time>{stamp(m)}</time>
                </header>
                {renderBody(m)}
              </div>
            ))}
          </details>
        )}
        {earlier && (
          <button className="secondary" disabled={loading} onClick={() => void loadOlder()}>
            Load older posts
          </button>
        )}
        {error && !compose && <p role="alert">{error}</p>}
      </div>
      {history && (
        <Dialog
          title={history.action === "clear" ? "Clear previous messages?" : "Restore previous messages?"}
          close={() => { if (!busy) setHistory(undefined); }}
        >
          <div className="ws-fields notice-form">
            <p>
              {history.action === "clear" ? "Hide" : "Restore"} <strong>{history.count} previous {history.count === 1 ? "message" : "messages"}</strong> in <strong>{room.title}</strong> for everyone, including older pages.
              {" "}Published announcements and comments stay in place.
            </p>
            {history.open_questions > 0 && (
              <p>
                {history.action === "clear" ? "This also closes" : "This also reopens"} {history.open_questions} {history.open_questions === 1 ? "question" : "questions"} from these messages.
              </p>
            )}
            {history.action === "clear" && <p>The owner can restore these messages later.</p>}
            <footer>
              <button type="button" className="secondary" disabled={busy} onClick={() => setHistory(undefined)}>Cancel</button>
              <button type="button" className={history.action === "clear" ? "danger" : "primary"} disabled={busy} onClick={() => void changeHistory()}>
                {history.action === "clear" ? "Clear messages" : "Restore messages"}
              </button>
            </footer>
          </div>
        </Dialog>
      )}
      {compose && (
        <Dialog
          title={
            compose.action === "publish"
              ? "New announcement"
              : compose.action === "edit"
                ? "Edit post"
                : "Recall post"
          }
          close={() => {
            if (!busy) {
              setError("");
              setCompose(undefined);
            }
          }}
        >
          <form
            className="ws-fields notice-form"
            onSubmit={(e) => {
              e.preventDefault();
              void send();
            }}
          >
            {compose.action === "recall" ? (
              <p>Recall #{compose.item.seq}? This removes its text and attachments from the channel.</p>
            ) : (
              <>
                <label>
                  Message
                  <textarea
                    autoFocus
                    rows={7}
                    value={body}
                    maxLength={16000}
                    disabled={busy}
                    placeholder="Write a clear update for the channel"
                    onChange={(e) => {
                      setBody(e.target.value);
                      if (compose.action === "publish") drafts.set(draftKey(0), e.target.value);
                    }}
                  />
                </label>
                {compose.action === "publish" && (
                  <label>
                    Attachments
                    <input
                      type="file"
                      multiple
                      disabled={busy}
                      onChange={(e) => setFiles(Array.from(e.target.files ?? []))}
                    />
                  </label>
                )}
              </>
            )}
            {error && <p role="alert">{error}</p>}
            <footer>
              <button
                type="button"
                className="secondary"
                disabled={busy}
                onClick={() => {
                  setError("");
                  setCompose(undefined);
                }}
              >
                Cancel
              </button>
              <button
                className={compose.action === "recall" ? "danger" : "primary"}
                disabled={
                  busy ||
                  !canPublish ||
                  (compose.action !== "recall" &&
                    !body.trim() &&
                    !(compose.action === "publish" && files.length))
                }
              >
                {compose.action === "publish"
                  ? "Publish announcement"
                  : compose.action === "edit"
                    ? "Save changes"
                    : "Confirm recall"}
              </button>
            </footer>
          </form>
        </Dialog>
      )}
    </section>
  );
}
