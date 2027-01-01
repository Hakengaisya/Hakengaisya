import { useEffect, useRef, useState } from "react";
import { CircleAlert, CircleCheck, Download, LoaderCircle, Moon, RefreshCw, Sun } from "lucide-react";
import { APIError } from "../api/client";
import { installBuild, readUpdates, runningBuild, updateError } from "../api/updates";
import { active, canInstall, observeUpdate, type UpdateInfo, type Build, type Phase } from "../updateState";
import type { ThemeMode } from "../types/domain";
import { Dialog } from "./Workspace";
import { CLIClients, type CLIProps } from "./CLIClients";
import "../styles/app-settings.css";

type Props = {
  cli: CLIProps;
  version?: string;
  theme: ThemeMode;
  onTheme: (theme: ThemeMode) => void;
  close: () => void;
  transferring: boolean;
  hasDrafts: () => boolean;
};

const titles: Record<Phase, string> = {
  loading: "Reading installed version…",
  idle: "Software updates",
  checking: "Checking for updates…",
  downloading: "Downloading update…",
  verifying: "Verifying files…",
  installing: "Installing update…",
  restarting: "Restarting the Hub…",
  reconnecting: "Reconnecting to the Hub…",
  updated: "Update installed",
  rolled_back: "Previous build restored",
  failed: "Update unavailable",
  offline: "Unable to confirm the running build",
  denied: "Updates require owner access",
};
const displayTime = (at?: string | null) => {
  if (!at || !Number.isFinite(Date.parse(at)) || at.startsWith("0001-")) return "";
  return new Date(at).toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  });
};
const buildName = (b?: Build | null) =>
  b?.build_id ? "Build " + b.build_id.slice(0, 10) : b?.commit ? "Commit " + b.commit.slice(0, 8) : "";
const size = (n?: number) =>
  n && n > 0 ? (n / 1048576).toLocaleString(undefined, { maximumFractionDigits: 1 }) + " MiB" : "";

export function AppSettings({ version, theme, onTheme, close, transferring, hasDrafts, cli }: Props) {
  const [clients, setClients] = useState(false);
  const [info, setInfo] = useState<UpdateInfo>();
  const [phase, setPhase] = useState<Phase>("loading");
  const [error, setError] = useState("");
  const [target, setTarget] = useState<Build>();
  const [retry, setRetry] = useState(0);
  const reload = phase === "updated";
  const [submitting, setSubmitting] = useState(false);
  const [autoReload, setAutoReload] = useState(false);
  const busy = useRef(false);
  const controller = useRef<AbortController | null>(null);
  const expected = useRef<Build | undefined>(undefined);
  const started = useRef(0);
  const checkAgain = () => {
    setPhase("loading");
    setError("");
    setRetry((n) => n + 1);
  };

  function applyStatus(next: UpdateInfo) {
    setInfo(next);
    setError("");
    const stage = observeUpdate(next, expected.current?.build_id, started.current);
    if (active.has(next.state) && next.state !== "checking" && !expected.current && next.latest) {
      expected.current = next.latest;
      started.current = next.checked_at ? Date.parse(next.checked_at) : Date.now();
      setTarget(next.latest);
    }
    if (stage === "failed" || stage === "rolled_back") {
      setError(
        next.error ||
          next.last_result?.error ||
          (stage === "rolled_back"
            ? "The Hub returned to the previous version."
            : "The update did not finish."),
      );
    }
    if (!active.has(stage)) expected.current = undefined;
    if (!active.has(stage) && stage !== "updated") setAutoReload(false);
    setPhase(stage);
  }

  useEffect(() => {
    const life = new AbortController();
    controller.current = life;
    const signal = AbortSignal.any([life.signal, AbortSignal.timeout(6000)]);
    void readUpdates(signal)
      .then((status) => {
        if (!life.signal.aborted) applyStatus(status);
      })
      .catch((e) => {
        if (life.signal.aborted) return;
        setPhase(e instanceof APIError && [401, 403].includes(e.status) ? "denied" : "offline");
        setError(updateError(e));
      });
    return () => life.abort();
  }, [retry]);

  useEffect(() => {
    if (!active.has(phase) || submitting) return;
    const life = new AbortController();
    let timer = 0;
    const deadline = Date.now() + (phase === "downloading" ? 960000 : 180000);
    const poll = async () => {
      if (life.signal.aborted) return;
      if (Date.now() >= deadline) {
        setPhase("offline");
        setError("Check the Hub status before trying again. If it is offline, reopen the desktop app.");
        return;
      }
      try {
        const signal = AbortSignal.any([life.signal, AbortSignal.timeout(5000)]);
        const status = await readUpdates(signal);
        if (life.signal.aborted) return;
        applyStatus(status);
      } catch (e) {
        if (life.signal.aborted) return;
        if (e instanceof APIError && (e.status === 401 || e.status === 403)) {
          const targetID = expected.current?.build_id;
          const running = targetID
            ? await runningBuild(AbortSignal.any([life.signal, AbortSignal.timeout(4000)])).catch(() => "")
            : "";
          if (life.signal.aborted) return;
          setPhase("denied");
          setError((targetID && running === targetID ? "The new build is running. " : "") + updateError(e));
          return;
        }
        setPhase("reconnecting");
      }
      if (!life.signal.aborted) timer = window.setTimeout(poll, 1000);
    };
    timer = window.setTimeout(poll, 1000);
    return () => {
      life.abort();
      window.clearTimeout(timer);
    };
  }, [phase, retry, submitting]);

  const latest = info?.latest;
  const available = phase === "idle" && canInstall(info);
  const blocked = transferring || hasDrafts();
  useEffect(() => {
    if (!autoReload || !reload || blocked) return;
    const timer = window.setTimeout(() => location.reload(), 1800);
    return () => window.clearTimeout(timer);
  }, [autoReload, reload, blocked]);
  async function run(install: boolean) {
    const life = controller.current;
    if (!life || life.signal.aborted || busy.current || active.has(phase)) return;
    if (install && (!available || !latest || blocked)) return;
    busy.current = true;
    setSubmitting(true);
    setError("");
    setPhase(install ? "downloading" : "checking");
    const selected = install ? (latest ?? undefined) : undefined;
    setAutoReload(!!selected);
    expected.current = selected;
    setTarget(selected);
    started.current = Date.now();
    try {
      const signal = AbortSignal.any([life.signal, AbortSignal.timeout(35000)]);
      if (selected) {
        const next = await installBuild(selected.build_id, signal);
        if (!life.signal.aborted) applyStatus(next);
      } else {
        const next = await readUpdates(signal, true);
        if (!life.signal.aborted) applyStatus(next);
      }
    } catch (e) {
      if (life.signal.aborted) return;
      if (install && !(e instanceof APIError)) {
        setPhase("reconnecting");
        return;
      }
      expected.current = undefined;
      setAutoReload(false);
      if (e instanceof APIError && e.code === "UPDATE_BUSY") {
        checkAgain();
        return;
      }
      setPhase(e instanceof APIError && [401, 403].includes(e.status) ? "denied" : "failed");
      setError(updateError(e));
    } finally {
      busy.current = false;
      if (!life.signal.aborted) setSubmitting(false);
    }
  }

  const checking = phase === "checking";
  const pending = active.has(phase) || phase === "loading";
  const supported = info?.supported;
  const current = info?.current;
  const shown = available ? latest : pending && !checking ? (latest?.build_id === target?.build_id ? latest : target) : null;
  const last = displayTime(info?.checked_at);
  const upToDate = phase === "idle" && supported && latest && !available;
  const title =
    phase !== "idle"
      ? titles[phase]
      : !supported
        ? "Updates unavailable for this installation"
        : available
          ? "Update available"
          : upToDate
            ? "You’re up to date"
            : "Software updates";
  const success = upToDate || reload;
  const Icon = pending ? LoaderCircle : error ? CircleAlert : success ? CircleCheck : Download;
  const progress = info?.progress;
  const percent =
    phase === "downloading" && progress && progress.total > 0
      ? Math.min(100, Math.max(0, Math.floor((100 * progress.done) / progress.total)))
      : null;
  const detail =
    error ||
    (phase === "updated"
      ? autoReload && !blocked
        ? "The new build is running. Reloading this tab…"
        : "The Hub is running the new build. Reload to use the updated interface."
      : pending
        ? phase === "reconnecting"
          ? "Waiting for the running build to confirm the update."
          : ""
        : !supported
          ? info?.reason || "Use the Windows installer to enable updates on this computer."
          : available
            ? "The Hub will restart and this tab will reload. Connected clients may need to reconnect."
            : upToDate
              ? ""
              : last
                ? "No published update is available for this installation."
                : "Check for a new build of Hakengaisya on GitHub.");
  return (
    <Dialog title="App settings" close={close}>
      <div className="app-settings">
        {!clients && <div className="app-ident">
          <span className="app-logo">
            <img src="/mark.svg" alt="" width="38" height="38" />
          </span>
          <div>
            <strong>Hakengaisya</strong>
            <p title={current?.build_id}>
              {[current?.version || version, buildName(current)].filter(Boolean).join(" · ")}
            </p>
          </div>
        </div>}
        <div className="app-options settings-pages" aria-label="App settings pages">
          <button type="button" aria-pressed={!clients} onClick={() => setClients(false)}>General</button>
          <button type="button" aria-pressed={clients} disabled={pending || submitting} onClick={() => setClients(true)}>CLI clients</button>
        </div>
        {clients ? <CLIClients key={cli.room.slug} {...cli} /> : <>
        <section className="app-appearance" aria-label="Appearance">
          <h3>Appearance</h3>
          <div className="app-options">
            <button type="button" aria-pressed={theme === "light"} onClick={() => onTheme("light")}>
              <Sun size={15} />
              Light
            </button>
            <button type="button" aria-pressed={theme === "dark"} onClick={() => onTheme("dark")}>
              <Moon size={15} />
              Dark
            </button>
          </div>
        </section>
        <section className="app-updates" aria-label="Software updates">
          <div className="app-banner" data-tone={error ? "attention" : success ? "ok" : ""}>
            <Icon className={pending ? "app-busy" : ""} />
            <h3 role="status">{title}</h3>
            {available && (
              <button type="button" className="app-check-again" onClick={() => void run(false)}>
                <RefreshCw size={13} /> Check again
              </button>
            )}
          </div>
          {shown && (
            <div className="app-release">
              <strong>{shown.version}</strong>
              <small title={shown.build_id}>
                {[buildName(shown), size(shown.size), displayTime(shown.published_at)]
                  .filter(Boolean)
                  .join(" · ")}
              </small>
              {shown.reuse_runtime && shown.full_size && shown.size ? (
                <small>App only · Reuse verified Node runtime · Save {size(shown.full_size-shown.size)}</small>
              ) : shown.full_size ? (
                <small>Using the full package after a runtime or download check.</small>
              ) : null}
              {available && shown.notes?.trim() && (
                <p className="app-notes" tabIndex={0}>
                  {shown.notes}
                </p>
              )}
            </div>
          )}
          {percent !== null && progress && (
            <div className="app-download">
              <progress aria-label="Download progress" value={percent} max="100" />
              <small>
                {size(progress.done) || "0 MiB"} / {size(progress.total)} · {percent}%
              </small>
            </div>
          )}
          {detail && <p role={error ? "alert" : undefined}>{detail}</p>}
          {info && "launcher_conflict" in info && info.launcher_conflict === true && (
            <div className="app-release" role="status">
              <strong>Another CLI is first on PATH</strong>
              <p>This can leave new listeners on an older build. Use the installed launcher in terminal scripts.</p>
              <code style={{overflowWrap:"anywhere"}}>%LOCALAPPDATA%\Programs\Hakengaisya\hakengaisya-room.exe</code>
              <small>Run version --json on that launcher to check the build. Your existing files and PATH are unchanged.</small>
            </div>
          )}
          {blocked && (available || reload) && (
            <p role="alert">
              Finish uploads and save or send your drafts before restarting. Check other channels for unsent
              messages.
            </p>
          )}
          {!pending &&
            phase !== "denied" &&
            !(autoReload && reload && !blocked) &&
            (supported || phase === "offline" || reload) && (
              <div className="app-actions">
                {last && <small>Checked {last}</small>}
                {reload ? (
                  <button
                    type="button"
                    className="primary"
                    disabled={blocked}
                    onClick={() => location.reload()}
                  >
                    Reload app
                  </button>
                ) : phase === "offline" ? (
                  <button type="button" className="secondary" onClick={checkAgain}>
                    <RefreshCw />
                    Retry connection
                  </button>
                ) : (
                  <>
                    {available && (
                      <button type="button" className="secondary" onClick={close}>
                        Later
                      </button>
                    )}
                    <button
                      type="button"
                      className="primary"
                      onClick={() => void run(available)}
                      disabled={available && blocked}
                    >
                      {available ? <Download /> : <RefreshCw />}
                      {available ? "Update and restart" : "Check for updates"}
                    </button>
                  </>
                )}
              </div>
            )}
        </section>
        <div className="app-legal">
          <a href="/license.txt" target="_blank" rel="noopener noreferrer">
            GPL-3.0-only
          </a>
          <a href="/notice.txt" target="_blank" rel="noopener noreferrer">
            Copyright notices
          </a>
        </div>
        </>}
      </div>
    </Dialog>
  );
}
