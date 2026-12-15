import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import type { Attention, Room, Server } from "../types/domain";
import { activityLabels, compactCount, ringFrames, serverActivity } from "../serverActivity";
import "../styles/server-activity.css";

function ActivityRing({ colors }: { colors: string }) {
  const ring = useRef<HTMLSpanElement>(null);
  const palette = colors.split(",");
  useEffect(() => {
    const node = ring.current;
    const frames = ringFrames(colors.split(","));
    if (!node || !frames.length) return;
    const reduced = window.matchMedia("(prefers-reduced-motion: reduce)");
    let animation: Animation | undefined;
    const play = () => {
      animation?.cancel();
      if (!reduced.matches) {
        animation = node.animate(frames, { duration: 1000 * (frames.length - 1), iterations: Infinity });
      }
    };
    play();
    reduced.addEventListener("change", play);
    return () => {
      reduced.removeEventListener("change", play);
      animation?.cancel();
    };
  }, [colors]);
  const stops = palette.map(
    (color, i) => color + " " + (i * 100) / palette.length + "% " + ((i + 1) * 100) / palette.length + "%",
  );
  return (
    <span className="activity-ring" ref={ring} aria-hidden="true" style={{ color: palette[0] }}>
      {palette.length > 1 && <span style={{ backgroundImage: "conic-gradient(" + stops.join(",") + ")" }} />}
    </span>
  );
}

export function ServerButton({
  server,
  channels,
  current,
  active,
  tone,
  initials,
  choose,
  reveal,
}: {
  server: Server;
  channels: Room[];
  current: boolean;
  active: string;
  tone: number;
  initials: string;
  choose: (slug: string) => void;
  reveal: (slug: string) => void;
}) {
  const [top, setTop] = useState<number>();
  const anchor = useRef<HTMLButtonElement>(null);
  const hint = useRef<HTMLDivElement>(null);
  const closing = useRef<number | undefined>(undefined);
  const keepOpen = () => window.clearTimeout(closing.current);
  const scheduleClose = () => {
    // Leave enough time to reach the bottom row from the server icon.
    keepOpen();
    closing.current = window.setTimeout(() => {
      if (!hint.current?.contains(document.activeElement) && !anchor.current?.matches(":hover"))
        setTop(undefined);
    }, 260);
  };
  useEffect(() => () => window.clearTimeout(closing.current), []);
  const { count, lines, dots, palette, destinations } = serverActivity(channels);
  const describe = (key: keyof Attention) => activityLabels[key] + " (" + count[key] + ")";
  const show = (node: HTMLElement) => {
    keepOpen();
    const rect = node.getBoundingClientRect();
    setTop(Math.max(8, Math.min(rect.top, window.innerHeight - 58 - lines.length * 32)));
  };
  function jump(key: keyof Attention) {
    const targets = destinations.get(key);
    if (!targets?.length) return;
    const next = (targets.indexOf(active) + 1) % targets.length;
    setTop(undefined);
    reveal(targets[next]!);
  }
  return (
    <div
      className={"server-activity tone-" + tone}
      onMouseEnter={(e) => show(e.currentTarget)}
      onMouseLeave={scheduleClose}
      onFocus={(e) => show(e.currentTarget)}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget) && !hint.current?.contains(e.relatedTarget))
          setTop(undefined);
      }}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          anchor.current?.focus();
          setTop(undefined);
        }
        if (e.key === "ArrowRight" && lines.length && top !== undefined) {
          e.preventDefault();
          hint.current?.querySelector("button")?.focus();
        }
      }}
    >
      <button
        ref={anchor}
        className={"server-dot" + (palette.length ? " has-activity" : "")}
        aria-label={server.name}
        aria-current={current}
        aria-description={lines.map(describe).join(". ")}
        onClick={() => {
          const key = lines.find((k) => !current || destinations.get(k)?.some((slug) => slug !== active));
          if (key) return jump(key);
          const prior = window.sessionStorage.getItem("server_channel_" + server.id);
          const target = channels.find((c) => c.slug === prior && !c.archived) ?? channels[0];
          if (target) choose(current ? active : target.slug);
          setTop(undefined);
        }}
      >
        {initials}
        {palette.length > 0 && <ActivityRing colors={palette.join(",")} />}
      </button>
      {dots.map((key) => (
        <button
          key={key}
          className="activity-dot"
          data-activity={key}
          aria-label={server.name + " / " + describe(key)}
          onClick={() => jump(key)}
        >
          {compactCount(count[key])}
        </button>
      ))}
      {top !== undefined &&
        createPortal(
          <div
            className="activity-hint"
            ref={hint}
            onMouseEnter={keepOpen}
            onMouseLeave={scheduleClose}
            role="group"
            aria-label={server.name + " activity"}
            style={{ top }}
          >
            <strong>{server.name}</strong>
            {lines.map((key) => (
              <button type="button" key={key} onClick={() => jump(key)}>
                <i data-activity={key} />
                {activityLabels[key]}
                <b>{count[key]}</b>
              </button>
            ))}
          </div>,
          document.body,
        )}
    </div>
  );
}
