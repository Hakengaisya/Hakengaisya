import assert from "node:assert/strict";
import { createServer } from "vite";

interface BackdropRect {
  left: number;
  right: number;
  top: number;
  bottom: number;
}

interface BackdropTargetLike {
  tagName?: string;
  getBoundingClientRect?: () => BackdropRect;
}

interface BackdropPointerLike {
  button?: number;
  clientX: number;
  clientY: number;
  target: unknown;
  currentTarget: (BackdropTargetLike & object) | null;
}

interface BackdropController {
  onPointerDown: (e: BackdropPointerLike) => void;
  onPointerUp: (e: BackdropPointerLike) => void;
  onPointerCancel: () => void;
  onClick: (e: BackdropPointerLike) => void;
}

const server = await createServer({
  server: { middlewareMode: true },
  appType: "custom",
  logLevel: "silent",
});

try {
  const mod = await server.ssrLoadModule("/src/hooks/useBackdropDismiss.ts");
  const MAX_DRAG = mod.MAX_BACKDROP_CLICK_DRAG_PX as number;
  const MAX_HOLD = mod.MAX_BACKDROP_CLICK_HOLD_MS as number;
  const isBackdropHit = mod.isBackdropHit as (e: BackdropPointerLike) => boolean;
  const createController = mod.createBackdropDismissController as (
    onDismiss: () => void,
    now?: () => number,
  ) => BackdropController;

  const divBackdrop: BackdropTargetLike = { tagName: "DIV" };
  const childInput: BackdropTargetLike = { tagName: "INPUT" };
  const dialogRect: BackdropRect = { left: 220, right: 540, top: 100, bottom: 280 };
  const dialogEl: BackdropTargetLike = {
    tagName: "DIALOG",
    getBoundingClientRect: () => dialogRect,
  };

  interface TestCase {
    name: string;
    run: () => void;
  }

  const cases: TestCase[] = [
    {
      name: "quick primary click on div backdrop dismisses",
      run: () => {
        let nowMs = 1000;
        let dismissed = 0;
        const c = createController(() => {
          dismissed += 1;
        }, () => nowMs);
        c.onPointerDown({ button: 0, clientX: 20, clientY: 20, target: divBackdrop, currentTarget: divBackdrop });
        nowMs += 40;
        c.onPointerUp({ button: 0, clientX: 22, clientY: 21, target: divBackdrop, currentTarget: divBackdrop });
        c.onClick({ button: 0, clientX: 22, clientY: 21, target: divBackdrop, currentTarget: divBackdrop });
        assert.equal(dismissed, 1);
      },
    },
    {
      name: "drag from child input out onto backdrop does not dismiss",
      run: () => {
        let nowMs = 1000;
        let dismissed = 0;
        const c = createController(() => {
          dismissed += 1;
        }, () => nowMs);
        c.onPointerDown({ button: 0, clientX: 260, clientY: 140, target: childInput, currentTarget: divBackdrop });
        nowMs += 80;
        c.onPointerUp({ button: 0, clientX: 15, clientY: 15, target: divBackdrop, currentTarget: divBackdrop });
        c.onClick({ button: 0, clientX: 15, clientY: 15, target: divBackdrop, currentTarget: divBackdrop });
        assert.equal(dismissed, 0);
      },
    },
    {
      name: "press on backdrop then drag inside child does not dismiss",
      run: () => {
        let nowMs = 1000;
        let dismissed = 0;
        const c = createController(() => {
          dismissed += 1;
        }, () => nowMs);
        c.onPointerDown({ button: 0, clientX: 15, clientY: 15, target: divBackdrop, currentTarget: divBackdrop });
        nowMs += 80;
        c.onPointerUp({ button: 0, clientX: 260, clientY: 140, target: childInput, currentTarget: divBackdrop });
        c.onClick({ button: 0, clientX: 260, clientY: 140, target: divBackdrop, currentTarget: divBackdrop });
        assert.equal(dismissed, 0);
      },
    },
    {
      name: "drag sweep across backdrop exceeding threshold does not dismiss",
      run: () => {
        let nowMs = 1000;
        let dismissed = 0;
        const c = createController(() => {
          dismissed += 1;
        }, () => nowMs);
        c.onPointerDown({ button: 0, clientX: 20, clientY: 20, target: divBackdrop, currentTarget: divBackdrop });
        nowMs += 100;
        c.onPointerUp({ button: 0, clientX: 20 + MAX_DRAG + 25, clientY: 20, target: divBackdrop, currentTarget: divBackdrop });
        c.onClick({ button: 0, clientX: 20 + MAX_DRAG + 25, clientY: 20, target: divBackdrop, currentTarget: divBackdrop });
        assert.equal(dismissed, 0);
      },
    },
    {
      name: "long press on backdrop exceeding hold threshold does not dismiss",
      run: () => {
        let nowMs = 1000;
        let dismissed = 0;
        const c = createController(() => {
          dismissed += 1;
        }, () => nowMs);
        c.onPointerDown({ button: 0, clientX: 20, clientY: 20, target: divBackdrop, currentTarget: divBackdrop });
        nowMs += MAX_HOLD + 220;
        c.onPointerUp({ button: 0, clientX: 20, clientY: 20, target: divBackdrop, currentTarget: divBackdrop });
        c.onClick({ button: 0, clientX: 20, clientY: 20, target: divBackdrop, currentTarget: divBackdrop });
        assert.equal(dismissed, 0);
      },
    },
    {
      name: "secondary mouse button on backdrop does not dismiss",
      run: () => {
        let dismissed = 0;
        const c = createController(() => {
          dismissed += 1;
        }, () => 1000);
        c.onPointerDown({ button: 2, clientX: 20, clientY: 20, target: divBackdrop, currentTarget: divBackdrop });
        c.onPointerUp({ button: 2, clientX: 20, clientY: 20, target: divBackdrop, currentTarget: divBackdrop });
        c.onClick({ button: 2, clientX: 20, clientY: 20, target: divBackdrop, currentTarget: divBackdrop });
        assert.equal(dismissed, 0);
      },
    },
    {
      name: "native dialog scrollbar or border drag-out stays open",
      run: () => {
        assert.equal(
          isBackdropHit({ button: 0, clientX: 537, clientY: 140, target: dialogEl, currentTarget: dialogEl }),
          false,
        );
        let nowMs = 1000;
        let dismissed = 0;
        const c = createController(() => {
          dismissed += 1;
        }, () => nowMs);
        // Simulate pressing dialog right scrollbar (x=537 inside rect [220..540]) then releasing on ::backdrop (10,10).
        c.onPointerDown({ button: 0, clientX: 537, clientY: 140, target: dialogEl, currentTarget: dialogEl });
        nowMs += 50;
        c.onPointerUp({ button: 0, clientX: 10, clientY: 10, target: dialogEl, currentTarget: dialogEl });
        c.onClick({ button: 0, clientX: 10, clientY: 10, target: dialogEl, currentTarget: dialogEl });
        assert.equal(dismissed, 0);
      },
    },
    {
      name: "native dialog true ::backdrop click dismisses and pointercancel aborts",
      run: () => {
        let nowMs = 1000;
        let dismissed = 0;
        const c = createController(() => {
          dismissed += 1;
        }, () => nowMs);

        // pointercancel resets armed state.
        c.onPointerDown({ button: 0, clientX: 10, clientY: 10, target: dialogEl, currentTarget: dialogEl });
        c.onPointerCancel();
        c.onPointerUp({ button: 0, clientX: 10, clientY: 10, target: dialogEl, currentTarget: dialogEl });
        c.onClick({ button: 0, clientX: 10, clientY: 10, target: dialogEl, currentTarget: dialogEl });
        assert.equal(dismissed, 0);

        // Quick click strictly outside dialog box dismisses once.
        c.onPointerDown({ button: 0, clientX: 10, clientY: 10, target: dialogEl, currentTarget: dialogEl });
        nowMs += 30;
        c.onPointerUp({ button: 0, clientX: 12, clientY: 11, target: dialogEl, currentTarget: dialogEl });
        c.onClick({ button: 0, clientX: 12, clientY: 11, target: dialogEl, currentTarget: dialogEl });
        assert.equal(dismissed, 1);
      },
    },
  ];

  for (const tc of cases) {
    tc.run();
    console.log(`PASS ${tc.name}`);
  }
  console.log(`ALL ${cases.length} BACKDROP DISMISS CASES PASSED`);
} finally {
  await server.close();
}
