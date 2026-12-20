import { useEffect, useRef, useState, type PointerEvent } from "react";
import { createPortal } from "react-dom";
import { ArrowUpDown } from "lucide-react";
import type { RoadmapItem } from "../types/domain";
import { moveSlots, moveStep, phaseLabel, scrollStep, type Group, type Slot } from "../roadmapMove";

type Drag = {
  pointer?: number;
  scroller: HTMLElement;
  startX: number;
  startY: number;
  x: number;
  y: number;
  stop: AbortController;
  started: boolean;
  index: number;
  origin: number;
  slots: Slot[];
  frame: number;
};
type Preview = { left: number; right: number; y: number; text: string };

export function RoadmapMove({
  item,
  groups,
  disabled,
  move,
}: {
  item: RoadmapItem;
  groups: Group[];
  disabled: boolean;
  move: (slot: Slot) => void;
}) {
  const button = useRef<HTMLButtonElement>(null);
  const current = useRef<Drag | null>(null);
  const [preview, display] = useState<Preview>();
  const label = "Move " + item.title;

  function finish(save = false) {
    const drag = current.current;
    if (!drag) return;
    current.current = null;
    drag.stop.abort();
    cancelAnimationFrame(drag.frame);
    if (drag.pointer !== undefined && button.current?.hasPointerCapture(drag.pointer))
      button.current.releasePointerCapture(drag.pointer);
    display(undefined);
    const slot = drag.slots[drag.index];
    if (save && drag.started && drag.index !== drag.origin && slot) move(slot);
  }

  useEffect(() => () => finish(), [groups, disabled]);

  function begin(pointer?: number, x = 0, y = 0) {
    const scroller = button.current?.closest<HTMLElement>(".roadmap-scroll");
    if (!scroller || disabled) return;
    const { slots, origin } = moveSlots(groups, item.id);
    if (origin < 0 || slots.length < 2) return;
    const stop = new AbortController();
    const { signal } = stop;
    window.addEventListener(
      "keydown",
      (e) => {
        if (e.key === "Escape") {
          e.preventDefault();
          finish();
        }
      },
      { capture: true, signal },
    );
    window.addEventListener("blur", () => finish(), { signal });
    const drag: Drag = {
      stop,
      scroller,
      slots,
      origin,
      index: origin,
      started: pointer === undefined,
      pointer,
      startX: x,
      startY: y,
      x,
      y,
      frame: 0,
    };
    current.current = drag;
    return drag;
  }

  function show(drag: Drag) {
    const slot = drag.slots[drag.index];
    if (!slot) {
      display(undefined);
      return;
    }
    const section = Array.from(drag.scroller.querySelectorAll<HTMLElement>(".roadmap-phase")).find(
      (s) => s.dataset.phase === slot.phase,
    );
    if (!section) return finish();
    const entries = Array.from(
      section.querySelectorAll<HTMLElement>(":scope > ul > [data-item-id]"),
    );
    const row = slot.before
      ? entries.find((el) => el.dataset.itemId === slot.before)
      : entries.filter((el) => el.dataset.itemId !== item.id).at(-1);
    const anchor = row ?? section.querySelector("h3");
    if (!anchor) return finish();
    if (drag.pointer === undefined) anchor.scrollIntoView({ block: "nearest" });
    const rect = anchor.getBoundingClientRect();
    const bounds = drag.scroller.getBoundingClientRect();
    const y = Math.min(
      bounds.bottom - 4,
      Math.max(bounds.top + 4, slot.before ? rect.top : rect.bottom),
    );
    const text = phaseLabel(slot.phase, groups) + " · " + (slot.index + 1) + " of " + slot.count;
    display((old) =>
      old?.y === y && old.text === text && old.left === rect.left && old.right === rect.right
        ? old
        : { left: rect.left, right: rect.right, y, text },
    );
  }

  function locate(drag: Drag, scroll: boolean) {
    const { scroller, x, y } = drag;
    const bounds = scroller.getBoundingClientRect();
    if (x < bounds.left || x > bounds.right || y < bounds.top || y > bounds.bottom) {
      drag.index = -1;
      display(undefined);
      return;
    }
    const step = scroll ? scrollStep(y, bounds.top, bounds.bottom) : 0;
    if (step) scroller.scrollTop += step;
    const sections = Array.from(scroller.querySelectorAll<HTMLElement>(".roadmap-phase"));
    const section =
      sections.filter((s) => s.getBoundingClientRect().top <= y).at(-1) ?? sections[0];
    if (!section || y > section.getBoundingClientRect().bottom + 18) {
      drag.index = -1;
      display(undefined);
      return;
    }
    const rows = Array.from(section.querySelectorAll<HTMLElement>(":scope > ul > [data-item-id]"));
    const before =
      rows.find((el) => {
        if (el.dataset.itemId === item.id) return false;
        const rect = el.getBoundingClientRect();
        return y < rect.top + rect.height / 2;
      })?.dataset.itemId ?? "";
    drag.index = drag.slots.findIndex(
      (s) => s.phase === section.dataset.phase && s.before === before,
    );
    show(drag);
  }

  function track(e: PointerEvent<HTMLButtonElement>) {
    const d = current.current;
    if (!d || d.pointer !== e.pointerId) return;
    d.x = e.clientX;
    d.y = e.clientY;
    if (!d.started && Math.hypot(d.x - d.startX, d.y - d.startY) < 4) return;
    if (d.frame) return;
    d.started = true;
    const draw = () => {
      if (current.current !== d) return;
      d.frame = 0;
      const previousTop = d.scroller.scrollTop;
      locate(d, true);
      if (current.current === d && d.scroller.scrollTop !== previousTop)
        d.frame = requestAnimationFrame(draw);
    };
    d.frame = requestAnimationFrame(draw);
  }

  return (
    <>
      <button
        type="button"
        className="plain roadmap-move"
        ref={button}
        disabled={disabled}
        title="Drag to reorder or change group. Use arrow keys, Enter to move or Escape to cancel."
        aria-label={label}
        aria-pressed={!!preview}
        aria-keyshortcuts="ArrowUp ArrowDown Enter Escape"
        onPointerDown={(e) => {
          if (!e.isPrimary || e.button !== 0 || current.current) return;
          const d = begin(e.pointerId, e.clientX, e.clientY);
          if (d) e.currentTarget.setPointerCapture(e.pointerId);
        }}
        onPointerMove={track}
        onPointerUp={(e) => {
          const d = current.current;
          if (!d || d.pointer !== e.pointerId) return;
          track(e);
          if (d.started) locate(d, false);
          finish(true);
        }}
        onPointerCancel={(e) => {
          if (current.current?.pointer === e.pointerId) finish();
        }}
        onLostPointerCapture={(e) => {
          if (current.current?.pointer === e.pointerId) finish();
        }}
        onBlur={() => {
          if (current.current?.pointer === undefined) finish();
        }}
        onKeyDown={(e) => {
          if (current.current?.pointer !== undefined) return;
          if (!["ArrowUp", "ArrowDown", "Home", "End", "Enter", " "].includes(e.key)) return;
          e.preventDefault();
          if ((e.key === "Enter" || e.key === " ") && current.current) {
            finish(true);
            return;
          }
          const drag = current.current ?? begin();
          if (!drag) return;
          drag.index = moveStep(e.key, drag.index, drag.slots);
          show(drag);
        }}
      >
        <ArrowUpDown size={16} aria-hidden />
      </button>
      {preview &&
        createPortal(
          <div
            className="roadmap-drop"
            role="status"
            style={{
              left: preview.left,
              top: preview.y,
              width: preview.right - preview.left,
            }}
          >
            <span>{preview.text}</span>
          </div>,
          document.body,
        )}
    </>
  );
}
