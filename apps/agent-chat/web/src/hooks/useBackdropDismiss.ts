import { useRef } from "react";
import type React from "react";

// Dismiss only when both pointerdown (primary button) and pointerup/click occur directly on the backdrop element,
// preventing accidental closes when users drag-select text from inside a dialog out onto the overlay.
export function useBackdropDismiss(onDismiss: () => void) {
  const startedOnBackdropRef = useRef(false);
  const endedOnBackdropRef = useRef(false);

  const reset = () => {
    startedOnBackdropRef.current = false;
    endedOnBackdropRef.current = false;
  };

  const onPointerDown: React.PointerEventHandler<HTMLElement> = (e) => {
    startedOnBackdropRef.current = e.button === 0 && e.target === e.currentTarget;
    endedOnBackdropRef.current = false;
  };

  const onPointerUp: React.PointerEventHandler<HTMLElement> = (e) => {
    endedOnBackdropRef.current = e.target === e.currentTarget;
  };

  const onClick: React.MouseEventHandler<HTMLElement> = (e) => {
    const shouldDismiss =
      startedOnBackdropRef.current &&
      endedOnBackdropRef.current &&
      e.target === e.currentTarget;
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
