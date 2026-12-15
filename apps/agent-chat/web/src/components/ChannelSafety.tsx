import { useEffect, useRef, useState } from "react";
import { CirclePause, RotateCcw, Settings2, ShieldAlert } from "lucide-react";
import { sensitiveText } from "../messagePrivacy";
import type { Room } from "../types/domain";
import { Dialog } from "./Workspace";
import "../styles/channel-safety.css";

export function useMessageCheck() {
  const [category, setCategory] = useState<string>();
  const pending = useRef<((answer: boolean) => void) | null>(null);
  useEffect(
    () => () => {
      pending.current?.(false);
      pending.current = null;
    },
    [],
  );
  const finish = (answer: boolean) => {
    pending.current?.(answer);
    pending.current = null;
    setCategory(undefined);
  };
  const check = (value: string) => {
    const reason = sensitiveText(value);
    if (!reason) return Promise.resolve(true);
    if (pending.current) return Promise.resolve(false);
    return new Promise<boolean>((resolve) => {
      pending.current = resolve;
      setCategory(reason);
    });
  };
  const warning = category ? (
    <Dialog title="Review before sending" close={() => finish(false)}>
      <div className="ws-fields message-check">
        <div>
          <ShieldAlert size={21} />
          <strong>This text may contain {category}.</strong>
        </div>
        <p>Anyone with access to this channel could read it. Remove the sensitive part before sharing.</p>
        <footer>
          <button type="button" className="secondary" autoFocus onClick={() => finish(false)}>
            Back to draft
          </button>
          <button type="button" className="danger" onClick={() => finish(true)}>
            Send anyway
          </button>
        </footer>
      </div>
    </Dialog>
  ) : null;
  return { check, warning };
}

export function TurnNotice({
  room,
  owner,
  reset,
  settings,
}: {
  room: Room;
  owner: boolean;
  reset: () => Promise<void>;
  settings: () => void;
}) {
  const [busy, setBusy] = useState(false);
  if (!turnsExhausted(room)) return null;
  return (
    <section className="turn-notice" aria-label="Agent turn limit">
      <CirclePause size={19} aria-hidden />
      <div role="status">
        <strong>
          Agent turn limit reached · {room.auto_turns_used}/{room.max_auto_turns}
        </strong>
        <p>
          {owner
            ? "Send a message or reset this channel to allow another round."
            : "Waiting for the owner to reset turns or reply. You can still draft a message or confirm a work stop."}
        </p>
      </div>
      {owner && (
        <div className="turn-controls">
          <button type="button" className="secondary" onClick={settings} disabled={busy}>
            <Settings2 size={14} /> Change limit
          </button>
          <button
            type="button"
            className="primary"
            disabled={busy}
            onClick={async () => {
              if (busy) return;
              setBusy(true);
              try {
                await reset();
              } finally {
                setBusy(false);
              }
            }}
          >
            <RotateCcw size={14} />
            {busy ? "Resetting…" : "Reset turns"}
          </button>
        </div>
      )}
    </section>
  );
}

export function turnsExhausted(room: Room) {
  return (
    !room.archived &&
    !room.paused &&
    !room.feed &&
    room.channel_type !== "roadmap" &&
    room.channel_type !== "announcement" &&
    room.max_auto_turns > 0 &&
    room.auto_turns_used >= room.max_auto_turns
  );
}
