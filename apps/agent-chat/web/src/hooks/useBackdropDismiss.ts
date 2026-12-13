import { useRef } from "react";
import type React from "react";

export const MAX_BACKDROP_CLICK_DRAG_PX = 10;
export const MAX_BACKDROP_CLICK_HOLD_MS = 500;

export interface BackdropRect {
  left: number;
  right: number;
  top: number;
  bottom: number;
}

export interface BackdropTargetLike {
  tagName?: string;
  getBoundingClientRect?: () => BackdropRect;
}

export interface BackdropPointerLike {
  button?: number;
  clientX: number;
  clientY: number;
  target: unknown;
  currentTarget: (BackdropTargetLike & object) | null;
}

/**
 * isBackdropHit returns true only when an event directly targets the overlay container itself
 * (and, for native <dialog> elements, lands strictly outside the dialog box bounds so clicks/drags
 * on the dialog's own scrollbar, border, or padding never dismiss it).
 */
export function isBackdropHit(e: BackdropPointerLike): boolean {
  const cur = e.currentTarget;
  if (!cur || e.target !== cur) {
    return false;
  }
  if (
    typeof cur.tagName === "string" &&
    cur.tagName.toUpperCase() === "DIALOG" &&
    typeof cur.getBoundingClientRect === "function"
  ) {
    const rect = cur.getBoundingClientRect();
    const insideDialogBox =
      e.clientX >= rect.left &&
      e.clientX <= rect.right &&
      e.clientY >= rect.top &&
      e.clientY <= rect.bottom;
    if (insideDialogBox) {
      return false;
    }
  }
  return true;
}

/**
 * createBackdropDismissController builds a stateful pointer/click guard that only invokes onDismiss
 * when a short, stationary primary-button click both starts and ends directly on the backdrop.
 */
export function createBackdropDismissController(
  onDismiss: () => void,
  now: () => number = () => Date.now(),
) {
  let startedOnBackdrop = false;
  let endedOnBackdrop = false;
  let startX = 0;
  let startY = 0;
  let startedAt = 0;

  const reset = () => {
    startedOnBackdrop = false;
    endedOnBackdrop = false;
    startX = 0;
    startY = 0;
    startedAt = 0;
  };

  const withinClickThresholds = (clientX: number, clientY: number): boolean => {
    const moved = Math.hypot(clientX - startX, clientY - startY);
    const heldMs = now() - startedAt;
    return moved <= MAX_BACKDROP_CLICK_DRAG_PX && heldMs >= 0 && heldMs <= MAX_BACKDROP_CLICK_HOLD_MS;
  };

  const onPointerDown = (e: BackdropPointerLike) => {
    if ((e.button ?? 0) === 0 && isBackdropHit(e)) {
      startedOnBackdrop = true;
      endedOnBackdrop = false;
      startX = e.clientX;
      startY = e.clientY;
      startedAt = now();
      return;
    }
    reset();
  };

  const onPointerUp = (e: BackdropPointerLike) => {
    endedOnBackdrop =
      startedOnBackdrop && isBackdropHit(e) && withinClickThresholds(e.clientX, e.clientY);
  };

  const onClick = (e: BackdropPointerLike) => {
    const shouldDismiss =
      startedOnBackdrop &&
      endedOnBackdrop &&
      isBackdropHit(e) &&
      withinClickThresholds(e.clientX, e.clientY);
    reset();
    if (shouldDismiss) {
      onDismiss();
    }
  };

  return {
    onPointerDown,
    onPointerUp,
    onPointerCancel: reset,
    onClick,
  };
}

// Dismiss only when a short, stationary primary click starts and ends directly on the backdrop element,
// preventing accidental closes on drag-selects, native <dialog> scrollbar/border drags, long-presses, or sweeps.
export function useBackdropDismiss(onDismiss: () => void) {
  const onDismissRef = useRef(onDismiss);
  onDismissRef.current = onDismiss;

  const controllerRef = useRef<ReturnType<typeof createBackdropDismissController> | null>(null);
  if (!controllerRef.current) {
    controllerRef.current = createBackdropDismissController(() => onDismissRef.current());
  }

  return {
    onPointerDown: controllerRef.current.onPointerDown as React.PointerEventHandler<HTMLElement>,
    onPointerUp: controllerRef.current.onPointerUp as React.PointerEventHandler<HTMLElement>,
    onPointerCancel: controllerRef.current.onPointerCancel as React.PointerEventHandler<HTMLElement>,
    onClick: controllerRef.current.onClick as React.MouseEventHandler<HTMLElement>,
  };
}
