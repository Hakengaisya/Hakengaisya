const relative = new Intl.RelativeTimeFormat(undefined, { numeric: "always" });
const exact = new Intl.DateTimeFormat(undefined, {
  year: "numeric", month: "short", day: "numeric",
  hour: "2-digit", minute: "2-digit", second: "2-digit",
  hourCycle: "h23", timeZoneName: "longOffset",
});

export function messageAge(iso: string, now: number) {
  const instant = Date.parse(iso);
  if (!Number.isFinite(instant)) return "";
  const minutes = Math.floor((now - instant) / 60000);
  if (minutes < 0) return exactMessageTime(iso);
  if (minutes < 1) return "Just now";
  if (minutes < 60) return relative.format(-minutes, "minute");
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return relative.format(-hours, "hour");
  const days = Math.floor(hours / 24);
  if (days < 30) return relative.format(-days, "day");
  return relative.format(-Math.floor(days / 30), "month");
}

export function exactMessageTime(iso: string) {
  const date = new Date(iso);
  if (!Number.isFinite(date.getTime())) return "";
  const zone = exact.resolvedOptions().timeZone;
  return exact.format(date) + (zone ? " · " + zone : "");
}
