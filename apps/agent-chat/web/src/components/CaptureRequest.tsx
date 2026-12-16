import { useState, type FormEvent } from "react";
import { api } from "../api/client";
import type { Message, Room } from "../types/domain";
import { Dialog } from "./Workspace";

export function CaptureRequest({ message, roadmaps, close, saved }: {
  message: Message;
  roadmaps: Room[];
  close: () => void;
  saved: (slug: string, id: string) => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const data = new FormData(event.currentTarget);
    const field = (key: string) => String(data.get(key) ?? "").trim();
    const slug = field("roadmap");
    if (!roadmaps.some(room => room.slug === slug)) return;
    const source = {
      room: message.room_slug, id: message.id, seq: message.seq,
      created_at: message.created_at, edited_at: message.edited_at || undefined,
    };
    setBusy(true);
    setError("");
    try {
      const result = await api.updateRoadmap(slug, [{
        op: "capture", message_source: source, title: field("title"), phase: field("phase"), details: field("details"),
      }]);
      const entry = result.find(item => item.message_source?.id === source.id &&
        item.message_source.room === source.room && item.message_source.edited_at === source.edited_at);
      if (!entry) throw new Error("Check the destination roadmap. The source is no longer available.");
      saved(slug, entry.id);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Unable to save the request.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog title="Add to roadmap" close={() => { if (!busy) close(); }}>
      <form className="ws-fields task-form" onSubmit={submit}>
        <div className="task-source">
          <strong>#{message.room_slug} · Message #{message.seq} · {message.author_name}</strong>
          <blockquote>{message.content || "Attachment only"}</blockquote>
          <small>The roadmap will show what you enter below. The original message and attachments stay in chat.</small>
        </div>
        <label>
          Roadmap
          <select name="roadmap" required defaultValue={roadmaps.length === 1 ? roadmaps[0]?.slug : ""}>
            <option disabled value="">Select a roadmap</option>
            {roadmaps.map(room => <option value={room.slug} key={room.slug}>{room.title}</option>)}
          </select>
        </label>
        <label>
          Request title
          <input name="title" required maxLength={200} placeholder="What should the team investigate?" />
        </label>
        <label>
          Phase (optional)
          <input name="phase" maxLength={80} />
        </label>
        <label>
          Request summary (optional)
          <textarea name="details" maxLength={4000} rows={3} placeholder="Describe the need and any open questions" />
        </label>
        {error && <p role="alert">{error}</p>}
        <footer>
          <button className="secondary" type="button" disabled={busy} onClick={close}>Cancel</button>
          <button className="primary" type="submit" disabled={busy || !roadmaps.length}>
            {busy ? "Saving…" : "Save request"}
          </button>
        </footer>
      </form>
    </Dialog>
  );
}
