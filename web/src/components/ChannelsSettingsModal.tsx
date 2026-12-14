import React, { useEffect, useMemo, useState } from "react";
import {
  Archive,
  ArchiveRestore,
  ArrowRight,
  Pause,
  Play,
  RotateCcw,
  Save,
  Settings,
  X,
} from "lucide-react";
import { useBackdropDismiss } from "../hooks/useBackdropDismiss";
import { type Room } from "../types/domain";

export interface RoomSettingsPatch {
  title?: string;
  topic?: string;
  workspace?: string;
  paused?: boolean;
  archived?: boolean;
  max_auto_turns?: number;
  reset_auto_turns?: boolean;
}

interface ChannelsSettingsModalProps {
  rooms: Room[];
  activeSlug: string;
  onClose: () => void;
  onSelectRoom: (slug: string) => void;
  onUpdateRoom: (slug: string, patch: RoomSettingsPatch) => Promise<void>;
  onNotify: (msg: string) => void;
}

type ChannelTab = "active" | "archived" | "all";

interface ChannelSettingsRowProps {
  room: Room;
  isActive: boolean;
  onSelect: () => void;
  onUpdate: (patch: RoomSettingsPatch) => Promise<void>;
}

const ChannelSettingsRow: React.FC<ChannelSettingsRowProps> = ({
  room,
  isActive,
  onSelect,
  onUpdate,
}) => {
  const [title, setTitle] = useState(room.title);
  const [topic, setTopic] = useState(room.topic);
  const [workspace, setWorkspace] = useState(room.workspace ?? "");
  const [turnsDraft, setTurnsDraft] = useState(String(room.max_auto_turns));
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    setTitle(room.title);
    setTopic(room.topic);
    setWorkspace(room.workspace ?? "");
    setTurnsDraft(String(room.max_auto_turns));
  }, [room.slug, room.title, room.topic, room.workspace, room.max_auto_turns]);

  const isRoadmap = room.channel_type === "roadmap";
  const parsedTurns = Number.parseInt(turnsDraft.trim(), 10);
  const turnsValid = isRoadmap || (!Number.isNaN(parsedTurns) && parsedTurns >= 0 && parsedTurns <= 1000);
  const trimmedTitle = title.trim();
  const dirty =
    (trimmedTitle.length > 0 && trimmedTitle !== room.title) ||
    topic.trim() !== room.topic ||
    workspace.trim() !== (room.workspace ?? "") ||
    (!isRoadmap && turnsValid && parsedTurns !== room.max_auto_turns);

  const runAction = async (patch: RoomSettingsPatch) => {
    if (saving) return;
    setSaving(true);
    try {
      await onUpdate(patch);
    } finally {
      setSaving(false);
    }
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!dirty || !turnsValid || saving) return;
    const patch: RoomSettingsPatch = {};
    if (trimmedTitle && trimmedTitle !== room.title) patch.title = trimmedTitle;
    if (topic.trim() !== room.topic) patch.topic = topic.trim();
    if (workspace.trim() !== (room.workspace ?? "")) patch.workspace = workspace.trim();
    if (!isRoadmap && parsedTurns !== room.max_auto_turns) patch.max_auto_turns = parsedTurns;
    if (Object.keys(patch).length === 0) return;
    await runAction(patch);
  };

  const capped = room.max_auto_turns > 0 && room.auto_turns_used >= room.max_auto_turns;

  return (
    <form className={isActive ? "channel-settings-row active" : "channel-settings-row"} onSubmit={(e) => void handleSave(e)}>
      <div className="channel-settings-row-head">
        <div className="channel-settings-id">
          <span className="mono" style={{ fontWeight: 650 }}>#{room.slug}</span>
          {isRoadmap && <span className="pill">Roadmap</span>}
          {isActive && <span className="pill pill-accent">当前</span>}
          {!isRoadmap && room.paused && <span className="pill pill-paused">已暂停</span>}
          {room.archived && <span className="pill pill-muted">已归档</span>}
          {!isRoadmap && (
            <span className={capped ? "pill pill-paused mono tabular" : "pill mono tabular"} title="自动轮次使用量 / 上限 (0 = ∞)">
              AI {room.auto_turns_used}/{room.max_auto_turns === 0 ? "∞" : room.max_auto_turns}
            </span>
          )}
        </div>
        <div className="channel-settings-actions">
          {!isActive && (
            <button type="button" className="btn" onClick={onSelect} title={`切换到 #${room.slug}`}>
              <ArrowRight size={12} />
              <span>进入</span>
            </button>
          )}
          {!isRoadmap && (
            <>
              <button
                type="button"
                className="btn"
                disabled={saving || room.auto_turns_used === 0}
                title="将本频道连续 AI 轮数清零"
                onClick={() => void runAction({ reset_auto_turns: true })}
              >
                <RotateCcw size={12} />
                <span>重置轮数</span>
              </button>
              <button
                type="button"
                className={room.paused ? "btn btn-primary" : "btn"}
                disabled={saving}
                onClick={() => void runAction({ paused: !room.paused })}
              >
                {room.paused ? <Play size={12} /> : <Pause size={12} />}
                <span>{room.paused ? "恢复" : "暂停"}</span>
              </button>
            </>
          )}
          {room.slug !== "general" && (
            <button
              type="button"
              className="btn"
              disabled={saving}
              onClick={() => void runAction({ archived: !room.archived })}
            >
              {room.archived ? <ArchiveRestore size={12} /> : <Archive size={12} />}
              <span>{room.archived ? "恢复归档" : "归档"}</span>
            </button>
          )}
        </div>
      </div>

      <div className="channel-settings-grid">
        <label className="channel-settings-field">
          <span>标题 (Title)</span>
          <input
            className="input"
            value={title}
            disabled={saving}
            onChange={(e) => setTitle(e.target.value)}
            placeholder={room.slug}
          />
        </label>
        {!isRoadmap && (
          <label className="channel-settings-field">
            <span>自动轮数上限 (0 = ∞)</span>
            <input
              type="number"
              min={0}
              max={1000}
              className="input mono tabular"
              value={turnsDraft}
              disabled={saving}
              onChange={(e) => setTurnsDraft(e.target.value)}
            />
          </label>
        )}
        <label className="channel-settings-field">
          <span>绑定工作区 (Workspace)</span>
          <input
            className="input mono"
            value={workspace}
            disabled={saving}
            onChange={(e) => setWorkspace(e.target.value)}
            placeholder="可选本地工作区路径"
          />
        </label>
        <label className="channel-settings-field span-2">
          <span>频道主题 (Topic)</span>
          <input
            className="input"
            value={topic}
            disabled={saving}
            onChange={(e) => setTopic(e.target.value)}
            placeholder="简述频道职责、上下文和边界约束"
          />
        </label>
        <div className="channel-settings-save">
          <button
            type="submit"
            className={dirty ? "btn btn-primary" : "btn"}
            disabled={!dirty || !turnsValid || saving}
          >
            <Save size={12} />
            <span>{saving ? "保存中..." : "保存更改"}</span>
          </button>
        </div>
      </div>
    </form>
  );
};

export const ChannelsSettingsModal: React.FC<ChannelsSettingsModalProps> = ({
  rooms,
  activeSlug,
  onClose,
  onSelectRoom,
  onUpdateRoom,
  onNotify,
}) => {
  const backdropDismiss = useBackdropDismiss(onClose);
  const [tab, setTab] = useState<ChannelTab>("active");
  const [batchTurns, setBatchTurns] = useState("50");
  const [batchSaving, setBatchSaving] = useState(false);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  const { activeRooms, archivedRooms } = useMemo(() => {
    const act: Room[] = [];
    const arch: Room[] = [];
    for (const r of rooms) {
      if (r.archived) arch.push(r);
      else act.push(r);
    }
    return { activeRooms: act, archivedRooms: arch };
  }, [rooms]);

  const filteredRooms = useMemo(() => {
    if (tab === "active") return activeRooms;
    if (tab === "archived") return archivedRooms;
    return rooms;
  }, [tab, activeRooms, archivedRooms, rooms]);

  const turnRooms = useMemo(
    () => activeRooms.filter((r) => r.channel_type !== "roadmap"),
    [activeRooms],
  );
  const parsedBatch = Number.parseInt(batchTurns.trim(), 10);
  const batchValid = !Number.isNaN(parsedBatch) && parsedBatch >= 0 && parsedBatch <= 1000;
  const anyActiveTurnsUsed = useMemo(
    () => turnRooms.some((r) => r.auto_turns_used > 0),
    [turnRooms],
  );

  const applyBatchTurns = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!batchValid || batchSaving || turnRooms.length === 0) return;
    setBatchSaving(true);
    try {
      let updatedCount = 0;
      for (const r of turnRooms) {
        if (r.max_auto_turns !== parsedBatch) {
          await onUpdateRoom(r.slug, { max_auto_turns: parsedBatch });
          updatedCount += 1;
        }
      }
      onNotify(
        updatedCount > 0
          ? `已将 ${updatedCount} 个活跃频道的轮数上限设为 ${parsedBatch === 0 ? "∞" : parsedBatch}`
          : "全部活跃频道均已处于该轮数上限",
      );
    } finally {
      setBatchSaving(false);
    }
  };

  const resetAllActiveTurns = async () => {
    if (batchSaving || !anyActiveTurnsUsed) return;
    setBatchSaving(true);
    try {
      let resetCount = 0;
      for (const r of turnRooms) {
        if (r.auto_turns_used > 0) {
          await onUpdateRoom(r.slug, { reset_auto_turns: true });
          resetCount += 1;
        }
      }
      onNotify(`已清零 ${resetCount} 个活跃频道的自动轮数计数`);
    } finally {
      setBatchSaving(false);
    }
  };

  return (
    <div className="modal-backdrop" {...backdropDismiss}>
      <div
        className="modal-card channels-settings-modal"
        role="dialog"
        aria-modal="true"
        aria-label="Channel and turn-limit management"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="modal-head">
          <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
            <Settings size={16} color="var(--signal-accent)" />
            <h2>频道与自动轮数统一管理</h2>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close settings">
            <X size={16} />
          </button>
        </div>

        <div className="modal-body" style={{ display: "flex", flexDirection: "column", gap: 14 }}>
          <form className="batch-turns-bar" onSubmit={(e) => void applyBatchTurns(e)}>
            <div style={{ display: "flex", flexDirection: "column", gap: 2 }}>
              <strong>统一设置全部活跃频道 AI 轮数上限</strong>
              <span style={{ fontSize: 11.5, color: "var(--ink-tertiary)" }}>
                填入 0 表示不限制自动回复轮数；人类成员每次发言也会自动将所在频道计数清零。
              </span>
            </div>
            <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
              <input
                type="number"
                min={0}
                max={1000}
                className="input mono tabular"
                style={{ width: 92 }}
                value={batchTurns}
                disabled={batchSaving}
                onChange={(e) => setBatchTurns(e.target.value)}
                aria-label="Batch max auto turns"
              />
              <button
                type="submit"
                className="btn btn-primary"
                disabled={!batchValid || batchSaving || turnRooms.length === 0}
              >
                {batchSaving ? "应用中..." : `应用到全部活跃频道 (${turnRooms.length})`}
              </button>
              {anyActiveTurnsUsed && (
                <button
                  type="button"
                  className="btn"
                  disabled={batchSaving}
                  onClick={() => void resetAllActiveTurns()}
                >
                  <RotateCcw size={12} />
                  <span>全部清零计数</span>
                </button>
              )}
            </div>
          </form>

          <div className="channel-filter-tabs" role="tablist" aria-label="Filter channels">
            <button
              type="button"
              role="tab"
              aria-selected={tab === "active"}
              className={tab === "active" ? "btn btn-primary" : "btn"}
              onClick={() => setTab("active")}
            >
              活跃 ({activeRooms.length})
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={tab === "archived"}
              className={tab === "archived" ? "btn btn-primary" : "btn"}
              onClick={() => setTab("archived")}
            >
              已归档 ({archivedRooms.length})
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={tab === "all"}
              className={tab === "all" ? "btn btn-primary" : "btn"}
              onClick={() => setTab("all")}
            >
              全部 ({rooms.length})
            </button>
          </div>

          <div className="channel-settings-list">
            {filteredRooms.length === 0 ? (
              <div style={{ padding: 20, textAlign: "center", color: "var(--ink-tertiary)", fontSize: 13 }}>
                当前分类下暂无频道。
              </div>
            ) : (
              filteredRooms.map((r) => (
                <ChannelSettingsRow
                  key={r.slug}
                  room={r}
                  isActive={r.slug === activeSlug}
                  onSelect={() => {
                    onSelectRoom(r.slug);
                    onClose();
                  }}
                  onUpdate={(patch) => onUpdateRoom(r.slug, patch)}
                />
              ))
            )}
          </div>
        </div>

        <div className="modal-foot">
          <button type="button" className="btn" onClick={onClose}>
            关闭
          </button>
        </div>
      </div>
    </div>
  );
};
