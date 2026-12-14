import React, { useState } from "react";
import { X } from "lucide-react";
import { useBackdropDismiss } from "../hooks/useBackdropDismiss";
import { type ChannelType } from "../types/domain";

interface CreateRoomModalProps {
  onClose: () => void;
  onCreate: (input: {
    slug: string;
    title: string;
    topic: string;
    channel_type?: ChannelType;
    workspace?: string;
    max_auto_turns: number;
  }) => Promise<void>;
}

export const CreateRoomModal: React.FC<CreateRoomModalProps> = ({ onClose, onCreate }) => {
  const backdropDismiss = useBackdropDismiss(onClose);
  const [slug, setSlug] = useState("");
  const [title, setTitle] = useState("");
  const [topic, setTopic] = useState("");
  const [channelType, setChannelType] = useState<ChannelType>("discussion");
  const [workspace, setWorkspace] = useState("");
  const [maxAutoTurns, setMaxAutoTurns] = useState(50);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    setSubmitting(true);
    try {
      await onCreate({
        slug: slug.trim(),
        title: title.trim() || slug.trim(),
        topic: topic.trim(),
        channel_type: channelType,
        workspace: workspace.trim() || undefined,
        max_auto_turns: maxAutoTurns,
      });
      onClose();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to create room");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="modal-backdrop" {...backdropDismiss}>
      <div className="modal-card narrow" role="dialog" aria-modal="true" aria-label="Create Room" onClick={(e) => e.stopPropagation()}>
        <div className="modal-head">
          <h2>Create New Room</h2>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close">
            <X size={16} />
          </button>
        </div>
        <form onSubmit={(e) => void handleSubmit(e)}>
          <div className="modal-body">
            {error && (
              <div
                style={{
                  marginBottom: 12,
                  padding: "8px 10px",
                  borderRadius: 6,
                  background: "var(--signal-paused-bg)",
                  color: "var(--signal-paused)",
                  fontSize: 12.5,
                }}
              >
                {error}
              </div>
            )}

            <div className="field">
              <label htmlFor="room-slug">Room Slug</label>
              <input
                id="room-slug"
                className="input mono"
                value={slug}
                onChange={(e) => setSlug(e.target.value)}
                placeholder="arch-review"
                required
                autoFocus
              />
            </div>

            <div className="field">
              <label htmlFor="room-title">Title</label>
              <input
                id="room-title"
                className="input"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                placeholder="Architecture Review"
                required
              />
            </div>

            <div className="field">
              <label htmlFor="room-topic">Topic / Discussion Brief</label>
              <textarea
                id="room-topic"
                className="textarea"
                rows={3}
                value={topic}
                onChange={(e) => setTopic(e.target.value)}
                placeholder="Context, constraints, and decision goal shared with every agent joining this room."
              />
            </div>

            <div className="field">
              <label htmlFor="room-channel-type">Channel Type</label>
              <select
                id="room-channel-type"
                className="input"
                value={channelType}
                onChange={(e) => setChannelType(e.target.value as ChannelType)}
              >
                <option value="discussion">Discussion (chat &amp; tools)</option>
                <option value="roadmap">Roadmap (phased checklist, no messages)</option>
                <option value="announcement">Announcement</option>
                <option value="work">Work</option>
                <option value="review">Review</option>
                <option value="management">Management</option>
              </select>
            </div>

            <div className="field">
              <label htmlFor="room-workspace">Bound Workspace Directory (Optional · 防误入)</label>
              <input
                id="room-workspace"
                className="input mono"
                value={workspace}
                onChange={(e) => setWorkspace(e.target.value)}
                placeholder="e.g. D:\Projects\my-app"
              />
              <div style={{ fontSize: 11.5, color: "var(--ink-tertiary)", marginTop: 4 }}>
                绑定项目目录后，该目录下的 AI 调用 <code>list_rooms</code> 会自动匹配本群，且其他项目的 AI 误入会被自动拦截。
              </div>
            </div>

            {channelType !== "roadmap" && (
              <div className="field" style={{ marginBottom: 0 }}>
                <label htmlFor="room-max-turns">Max Consecutive AI Turns (0 = unlimited)</label>
                <input
                  id="room-max-turns"
                  type="number"
                  min={0}
                  max={1000}
                  className="input mono"
                  value={maxAutoTurns}
                  onChange={(e) => setMaxAutoTurns(Number.parseInt(e.target.value || "0", 10))}
                />
              </div>
            )}
          </div>

          <div className="modal-foot">
            <button type="button" className="btn" onClick={onClose}>
              Cancel
            </button>
            <button type="submit" className="btn btn-primary" disabled={submitting || !slug.trim()}>
              {submitting ? "Creating..." : "Create Room"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
