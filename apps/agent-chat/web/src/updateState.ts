export type Build = {
  version: string;
  build_id: string;
  commit?: string;
  built_at?: string;
  published_at?: string;
  notes?: string;
  size?: number;
  full_size?: number;
  reuse_runtime?: boolean;
};

export type UpdateState =
  | "idle"
  | "checking"
  | "downloading"
  | "verifying"
  | "installing"
  | "restarting"
  | "failed";
export type UpdateInfo = {
  current: Build;
  supported: boolean;
  available: boolean;
  reason?: string;
  state: UpdateState;
  checked_at?: string | null;
  latest?: Build | null;
  progress?: { done: number; total: number } | null;
  last_result?: {
    status: "updated" | "rolled_back" | "failed";
    from: string;
    to: string;
    error?: string;
    finished_at: string;
  } | null;
  error?: string;
};

export const buildID = (id: unknown) => typeof id === "string" && /^[0-9a-f]{64}$/.test(id);
const phases = new Set([
  "idle",
  "checking",
  "downloading",
  "verifying",
  "installing",
  "restarting",
  "failed",
]);

export function parseInfo(data: UpdateInfo) {
  if (
    typeof data?.supported !== "boolean" ||
    typeof data.available !== "boolean" ||
    !phases.has(data.state) ||
    (data.available && !data.latest) ||
    (data.reason != null && typeof data.reason !== "string") ||
    (data.error != null && typeof data.error !== "string") ||
    (data.current?.commit != null && typeof data.current.commit !== "string") ||
    (data.checked_at != null && typeof data.checked_at !== "string") ||
    (data.latest?.notes != null && typeof data.latest.notes !== "string") ||
    (data.latest?.published_at != null && typeof data.latest.published_at !== "string") ||
    (data.latest?.size != null && !Number.isFinite(data.latest.size)) ||
    (data.latest?.reuse_runtime != null && typeof data.latest.reuse_runtime !== "boolean") ||
    (data.latest?.full_size != null && (!Number.isSafeInteger(data.latest.full_size) || data.latest.full_size <= 0)) ||
    (data.latest?.reuse_runtime && (!data.latest.size || data.latest.size < 0 || !data.latest.full_size || data.latest.size >= data.latest.full_size)) ||
    (data.progress && (!Number.isFinite(data.progress.done) || !Number.isFinite(data.progress.total))) ||
    (data.last_result?.error != null && typeof data.last_result.error !== "string") ||
    typeof data.current?.version !== "string" ||
    (data.current?.build_id != null && typeof data.current.build_id !== "string") ||
    (data.last_result &&
      (typeof data.last_result.finished_at !== "string" ||
        !["updated", "rolled_back", "failed"].includes(data.last_result.status))) ||
    (data.supported && !buildID(data.current.build_id)) ||
    (data.latest && (!buildID(data.latest.build_id) || typeof data.latest.version !== "string"))
  ) {
    throw new Error("The Hub returned incomplete update information. Check again before updating.");
  }
  return data;
}

export type Phase =
  | UpdateState
  | "loading"
  | "reconnecting"
  | "updated"
  | "rolled_back"
  | "offline"
  | "denied";
export const active = new Set<Phase>([
  "checking",
  "downloading",
  "verifying",
  "installing",
  "restarting",
  "reconnecting",
]);

export function canInstall(info?: UpdateInfo) {
  return !!(
    info?.supported &&
    info.state === "idle" &&
    !info.error &&
    info.available &&
    info.latest &&
    info.latest.build_id !== info.current.build_id &&
    buildID(info.current.build_id) &&
    buildID(info.latest.build_id)
  );
}

// A cached result can describe an earlier attempt at the same release.
export function observeUpdate(info: UpdateInfo, targetID?: string, started = 0): Phase {
  if (active.has(info.state)) return info.state;
  const result = info.last_result;
  const finished = result ? Date.parse(result.finished_at) : NaN;
  const fresh =
    !!result &&
    (targetID
      ? result.to === targetID && finished >= started - 1000
      : !info.checked_at || finished >= Date.parse(info.checked_at));
  if (info.state === "failed" || info.error) return "failed";
  if (fresh && result?.status === "rolled_back" && result.from === info.current.build_id)
    return "rolled_back";
  if (fresh && result?.status === "failed") return "failed";
  if (!targetID) return "idle";
  return info.current.build_id === targetID ? "updated" : "reconnecting";
}
