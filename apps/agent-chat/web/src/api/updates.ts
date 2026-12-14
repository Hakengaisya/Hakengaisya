import { APIError, request } from "./client";
import { buildID, parseInfo, type UpdateInfo } from "../updateState";

const base = "/api/v1/updates";

export async function readUpdates(signal: AbortSignal, check = false) {
  const data = await request<UpdateInfo>(base + (check ? "/check" : ""), {
    method: check ? "POST" : "GET",
    body: check ? "{}" : undefined,
    cache: "no-store",
    redirect: "error",
    signal,
  });
  return parseInfo(data);
}

export async function installBuild(build: string, signal: AbortSignal) {
  if (!buildID(build)) throw new Error("Check for updates again to select a valid build.");
  const response = await request<UpdateInfo>(base + "/apply", {
    method: "POST",
    body: JSON.stringify({ build_id: build }),
    cache: "no-store",
    redirect: "error",
    signal,
  });
  return parseInfo(response);
}

// A restart can end a desktop login. Verify the public build without sending a key.
export async function runningBuild(signal: AbortSignal) {
  const response = await fetch("/healthz", {
    cache: "no-store",
    redirect: "error",
    credentials: "omit",
    signal,
  });
  if (!response.ok) return "";
  const data = await response.json();
  return data?.status === "ok" && buildID(data.build_id) ? String(data.build_id) : "";
}

export function updateError(e: unknown) {
  if (e instanceof APIError) {
    if (e.code === "UPDATE_STALE") return "The available build changed. Check again before updating.";
    if (e.code === "UPDATE_NOT_NEWER") return "This build is already current. Check for updates again.";
    if (e.status === 401) return "Reopen Hakengaisya from the desktop to sign in again.";
    if (e.status === 403) return "Only the owner can manage updates on this computer.";
    if (e.status === 404 || e.status === 405) return "Install the latest Windows setup to enable updates.";
    if (e.code === "HTTP_ERROR") return "The update service is unavailable. Try again shortly.";
  }
  if (e instanceof TypeError) return "Could not reach the Hub. Check the connection and try again.";
  if (e instanceof DOMException && e.name === "TimeoutError")
    return "The update service took too long to respond. Try again.";
  return e instanceof Error ? e.message : "Unable to check for updates.";
}
