import { useEffect, useState } from "react";
import { ArrowRight, CheckCircle2, RefreshCw } from "lucide-react";
import { request } from "../api/client";
import type { Member } from "../types/domain";
import "../styles/cli-clients.css";

type SwitchInfo = {
  state: "ready" | "import_required" | "connected" | "unavailable";
  desktop_present: boolean;
  cli_present: boolean;
};

type Result = { member: Member; switch?: SwitchInfo };
const uuid = /^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/i;

export function AntigravitySwitch({ member, wake, setAutoWake }: {
  member: Member;
  wake: () => void;
  setAutoWake: () => void;
}) {
  const [info, setInfo] = useState<SwitchInfo>();
  const [target, setTarget] = useState("");
  const [confirmed, confirm] = useState(false);
  const [saving, save] = useState(false);
  const [error, fail] = useState("");
  const [retry, retryCheck] = useState(0);
  const path = "/api/v1/rooms/" + encodeURIComponent(member.room_slug) + "/cli-clients";
  const original = member.conversation_ref;
  const workspace = member.workspace;
  const id = member.member_id;
  const valid = uuid.test(original) && !!workspace;
  const blocked = member.muted || member.listener_active || !["idle", "offline"].includes(member.status);
  const bound = info?.state === "connected";
  const needsImport = info?.state === "import_required";
  const pending = needsImport && (!uuid.test(target.trim()) || !confirmed);

  useEffect(() => {
    if (!valid) return;
    const controller = new AbortController();
    setInfo(undefined);
    fail("");
    request<Result>(path, {
      method: "POST", headers: { "X-Hakengaisya-Owner": "board" },
      signal: controller.signal, cache: "no-store", redirect: "error",
      body: JSON.stringify({ action: "inspect_switch", client: "antigravity", member_id: id,
        original_conversation: original, workspace }),
    }).then(result => {
      if (controller.signal.aborted) return;
      if (!result.switch || result.member.member_id !== id || result.member.conversation_ref !== original)
        throw new Error("The seat changed. Reopen the member card.");
      setInfo(result.switch);
    }).catch(e => {
      if (!controller.signal.aborted) fail(e instanceof Error ? e.message : "Could not check the agy pairing.");
    });
    return () => controller.abort();
  }, [path, original, workspace, id, valid, retry]);

  const switchCLI = async () => {
    if (saving || pending || blocked || !info || bound || info.state === "unavailable") return;
    save(true);
    fail("");
    try {
      const result = await request<Result>(path, {
        method: "POST", headers: { "X-Hakengaisya-Owner": "board" },
        cache: "no-store", redirect: "error",
        body: JSON.stringify({ action: "switch_cli", client: "antigravity", member_id: id,
          original_conversation: original, conversation_ref: needsImport ? target.trim() : original,
          confirm_import: needsImport && confirmed, workspace }),
      });
      if (result.switch?.state !== "connected" || result.member.member_id !== id)
        throw new Error("Could not confirm the CLI connection. Refresh the member card.");
      setInfo(result.switch);
      setTarget("");
      confirm(false);
    } catch (e) {
      fail(e instanceof Error ? e.message : "Switch failed. Check the CLI and the original seat.");
    } finally {
      save(false);
    }
  };

  return (
    <section className="agy-switch" aria-label="Antigravity conversation">
      <header>
        <strong>{bound ? <><CheckCircle2 size={15} /> Antigravity CLI</> : "Antigravity conversation"}</strong>
        {valid && <button type="button" className="plain" aria-label="Check CLI again" disabled={saving}
          onClick={() => { confirm(false); retryCheck(v => v + 1); }}><RefreshCw size={15} /></button>}
      </header>
      {!valid ? <p>Reconnect the original conversation with its full ID and workspace first.</p> : <>
        <code>{original}</code>
        {!info && !error && <p role="status">Checking the paired CLI…</p>}
        {info?.state === "unavailable" && <p>Bound CLI conversation unavailable. Check the local agy session store.</p>}
        {bound && <>
          <p role="status">CLI linked to this seat. The Desktop window stays separate. Check a reply to verify delivery.</p>
          <div className="form-buttons">
            <button type="button" className="secondary" onClick={setAutoWake}>Auto-wake {member.auto_wake ? "on" : "off"}</button>
            <button type="button" className="secondary" disabled={!!blocked} onClick={wake}>Wake now</button>
          </div>
          <small>Waking this session may incur provider charges.</small>
        </>}
        {needsImport && <>
          <p>Open <code>agy</code>, use <code>/resume</code> → <strong>Other</strong> and confirm the original conversation. Importing creates a separate copy.</p>
          {info.desktop_present ? <>
            <label>Imported CLI conversation ID
              <input autoComplete="off" spellCheck={false} value={target} disabled={saving}
                placeholder="Full UUID of this employee’s copy"
                onKeyDown={e => { if (e.key === "Enter") e.preventDefault(); }}
                onChange={e => { setTarget(e.target.value); confirm(false); }} />
            </label>
            <label className="agy-confirm"><input type="checkbox" checked={confirmed} disabled={saving || !uuid.test(target.trim())}
              onChange={e => confirm(e.target.checked)} /> I verified this CLI copy belongs to {member.display_name}.</label>
          </> : <p>Original session unavailable. Reconnect the original client and check again.</p>}
        </>}
        {(info?.state === "ready" || (needsImport && info.desktop_present)) && <>
          <p>{info.state === "ready" ? "Matching CLI session found. " : ""}Switch only this channel. Keep access and read positions. No model call runs during the switch.</p>
          {blocked && <p>Stop the original listener and wait for the employee to be idle or offline. Check mute status.</p>}
          <button type="button" className="primary" disabled={saving || !!blocked || !!pending} onClick={() => void switchCLI()}>
            <ArrowRight size={15} />{saving ? "Switching…" : "Switch to CLI"}
          </button>
        </>}
      </>}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}
