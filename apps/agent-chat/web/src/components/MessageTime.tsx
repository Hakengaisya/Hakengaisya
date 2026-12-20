import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import { exactMessageTime, messageAge } from "../messageTime";
import "../styles/message-time.css";

let now = Date.now();
const listeners = new Set<() => void>();
let timer: number | undefined;
function tick() {
  now = Date.now();
  for (const listener of listeners) listener();
}
function visibility() {
  window.clearInterval(timer);
  if (!document.hidden) {
    tick();
    timer = window.setInterval(tick, 15000);
  }
}
function watch(listener: () => void) {
  if (!listeners.size) {
    visibility();
    document.addEventListener("visibilitychange", visibility);
  }
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
    if (!listeners.size) {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", visibility);
    }
  };
}
export function MessageTime({ iso, className = "" }: { iso: string; className?: string }) {
  const received = useMemo(() => Date.now(), [iso]);
  const snapshot = useCallback(() => messageAge(iso, Math.max(now, received)), [iso, received]);
  const label = useSyncExternalStore(watch, snapshot, snapshot);
  const full = useMemo(() => exactMessageTime(iso), [iso]);
  const id = useId();
  const target = useRef<HTMLTimeElement>(null);
  const panel = useRef<HTMLSpanElement>(null);
  const [open, show] = useState(false);
  useLayoutEffect(() => {
    if (!open || !target.current || !panel.current) return;
    const box = target.current.getBoundingClientRect();
    const hint = panel.current;
    const x = Math.min(window.innerWidth - hint.offsetWidth - 8, box.left + box.width / 2 - hint.offsetWidth / 2);
    const y = box.top - hint.offsetHeight - 7;
    hint.style.left = Math.max(8, x) + "px";
    hint.style.top = (y < 8 ? box.bottom + 7 : y) + "px";
  }, [open, full, label]);
  useEffect(() => {
    if (!open) return;
    const close = () => show(false);
    const outside = (event: Event) => { if (event.target !== target.current) close(); };
    window.addEventListener("scroll", close, true);
    window.addEventListener("resize", close);
    window.addEventListener("pointerdown", outside);
    return () => {
      window.removeEventListener("scroll", close, true);
      window.removeEventListener("resize", close);
      window.removeEventListener("pointerdown", outside);
    };
  }, [open]);
  if (!label) return null;
  return (
    <time ref={target} className={"relative-message-time " + className} dateTime={iso}
      tabIndex={0} data-visible={open} aria-label={label + " · " + full} aria-describedby={open ? id : undefined}
      onPointerEnter={e => { if (e.pointerType !== "touch") show(true); }}
      onPointerLeave={e => { if (e.pointerType !== "touch") show(false); }}
      onClick={() => show(true)} onFocus={() => show(true)} onBlur={() => show(false)}
      onKeyDown={e => {
        if (e.key === "Escape") show(false);
        if (e.key === "Enter" || e.key === " ") { e.preventDefault(); show(true); }
      }}>
      {label}
      {open && createPortal(<span ref={panel} id={id} role="tooltip" className="message-time-popover">{full}</span>, document.body)}
    </time>
  );
}
