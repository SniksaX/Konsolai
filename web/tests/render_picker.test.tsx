// WEB-27 P7 render tests: the folder picker is exactly two panes. Run through
// the Vite-built bundle (Node cannot load TSX): see tests/run-render-tests.mjs.
// The props include SSR-only state seams (initialParentEntries / initialRefusal
// / initialHome) so every documented state renders without a browser.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { WorkspacePicker } from "../src/components/WorkspacePicker";

const HOME = ["", "home", "u"].join("/");
const SHOP = `${HOME}/shop`;
const EMPTY = `${HOME}/empty`;

const SYSTEM_REFUSAL =
  "That folder is a system location; the agent could not safely write there. Pick a folder under your home or a project directory.";
const SENSITIVE_REFUSAL =
  "That folder is protected: it holds credentials or private data, so the agent cannot use it as a workspace.";

/** pickerProps is the shared SSR prop set; `as never` keeps the seam honest. */
function pickerProps(overrides: Record<string, unknown>): never {
  return {
    initialHome: HOME,
    fsList: async () => ({ path: SHOP, entries: [] }),
    fsMkdir: async () => ({ path: `${SHOP}/new` }),
    fsWorkspace: async () => ({ path: SHOP, allowed: true }),
    onCancel: () => undefined,
    onOpen: () => undefined,
    ...overrides,
  } as never;
}

function paneCount(html: string): number {
  return (html.match(/data-pane="/g) ?? []).length;
}

test("WEB-27 P7 the picker renders exactly two panes with the selected folder highlighted", () => {
  const html = renderToString(
    React.createElement(
      WorkspacePicker,
      pickerProps({
        initialPath: SHOP,
        initialParentEntries: [
          { name: "alpha", path: `${HOME}/alpha` },
          { name: "beta", path: `${HOME}/beta` },
          { name: "shop", path: SHOP },
        ],
        initialEntries: [
          { name: "src", path: `${SHOP}/src` },
          { name: "docs", path: `${SHOP}/docs` },
        ],
      }),
    ),
  );
  assert.match(html, /ws-miller--two/);
  assert.match(html, /ws-picker/);
  assert.equal(paneCount(html), 2, "the picker must render exactly two panes");
  assert.match(html, /data-pane="left"/);
  assert.match(html, /data-pane="right"/);
  // The left pane lists the folder that contains the selection and highlights it.
  assert.match(html, /data-side="left"[^>]*(?:alpha|beta|shop)/);
  assert.match(html, /alpha/);
  assert.match(html, /beta/);
  assert.match(
    html,
    /ws-entry--selected[^>]*aria-current="true"[^>]*>[\s\S]*?shop/,
    "the selected folder must be highlighted in the left pane",
  );
  // The right pane lists the selected folder's subfolders.
  assert.match(html, /data-side="right"[^>]*(?:src|docs)/);
  assert.match(html, /src/);
  assert.match(html, /docs/);
  // The old N-column Miller trail is gone.
  assert.doesNotMatch(html, /ws-column(?![\s\S]*ws-pane)/);
});

test("the folder dialog says what the folder is for", () => {
  const text = (asks?: string): string => renderToString(React.createElement(WorkspacePicker, pickerProps({ initialPath: SHOP, initialEntries: [], ...(asks === undefined ? {} : { asks }) })));
  assert.match(text(), /Choose a folder[\s\S]*A new session starts in the folder that you open here\./);
  assert.match(text("team"), /The team works in the folder that you open here\./);
  assert.match(text("project"), /The project gets the folder that you open here\./);
  assert.doesNotMatch(text("team"), /session starts/);
});

test("WEB-27 P7 a folder without subfolders says No subfolders", () => {
  const html = renderToString(
    React.createElement(
      WorkspacePicker,
      pickerProps({
        initialPath: EMPTY,
        initialParentEntries: [{ name: "empty", path: EMPTY }],
        initialEntries: [],
      }),
    ),
  );
  assert.match(html, /No subfolders/);
  assert.equal(paneCount(html), 2);
});

test("WEB-27 P7 the root case selects / in both panes", () => {
  const html = renderToString(
    React.createElement(
      WorkspacePicker,
      pickerProps({
        initialPath: "/",
        initialEntries: [
          { name: "etc", path: "/etc" },
          { name: "home", path: "/home" },
          { name: "tmp", path: "/tmp" },
        ],
      }),
    ),
  );
  assert.equal(paneCount(html), 2);
  assert.match(html, /ws-pane__head--current/);
  assert.match(html, /ws-breadcrumb__crumb--current[^>]*>\/</);
  assert.match(html, />etc</);
  assert.match(html, />home</);
  assert.match(html, />tmp</);
});

test("WEB-27 P7 breadcrumbs list /, Home and the current folder", () => {
  const html = renderToString(
    React.createElement(
      WorkspacePicker,
      pickerProps({
        initialPath: SHOP,
        initialEntries: [],
        initialParentEntries: [],
      }),
    ),
  );
  assert.match(html, /ws-breadcrumb/);
  assert.match(html, /aria-label="Folder breadcrumb"/);
  assert.match(html, />\/</);
  assert.match(html, />Home</);
  assert.match(html, />shop</);
  assert.match(html, /ws-breadcrumb__crumb--current[^>]*>shop</);
  // The root is a navigable crumb: its button carries the root path data.
  assert.match(html, /data-crumb-path="\/"/);
});

test("WEB-27 P7 the new-folder field targets the selected folder", () => {
  const html = renderToString(
    React.createElement(
      WorkspacePicker,
      pickerProps({ initialPath: SHOP, initialEntries: [], initialParentEntries: [] }),
    ),
  );
  assert.match(html, /New folder/);
  assert.match(html, /id="ws-new-name"/);
  assert.match(html, /ws-new/);
  assert.match(html, /Create folder/);
  assert.match(html, new RegExp(`data-mkdir-parent="${SHOP}"`));
  assert.match(html, />Cancel</);
  assert.match(html, />Open</);
});

test("WEB-27 P7 the two-pane wrapper fits the window", () => {
  const html = renderToString(
    React.createElement(
      WorkspacePicker,
      pickerProps({ initialPath: SHOP, initialEntries: [], initialParentEntries: [] }),
    ),
  );
  // The layout hooks the narrow-window media query targets are present.
  assert.match(html, /ws-picker--fit/);
  assert.match(html, /ws-miller--two/);
  assert.equal(paneCount(html), 2);
  assert.match(html, /dialog__footer/);
});

test("WEB-27 P7 a server refusal keeps the dialog open with the plain reason", () => {
  for (const refusal of [SYSTEM_REFUSAL, SENSITIVE_REFUSAL]) {
    const html = renderToString(
      React.createElement(
        WorkspacePicker,
        pickerProps({
          initialPath: SHOP,
          initialEntries: [],
          initialParentEntries: [],
          initialRefusal: refusal,
        }),
      ),
    );
    assert.match(html, /role="alert"/);
    assert.match(html, new RegExp(refusal.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
    // The dialog is still there and the footer is still reachable.
    assert.match(html, /role="dialog"/);
    assert.match(html, />Cancel</);
    assert.match(html, />Open</);
    assert.equal(paneCount(html), 2);
  }
});

test("Q16 the root pane shows one selected / row and no duplicate folder rows", () => {
  const html = renderToString(
    React.createElement(
      WorkspacePicker,
      pickerProps({
        initialPath: "/",
        initialEntries: [
          { name: "etc", path: "/etc" },
          { name: "home", path: "/home" },
          { name: "tmp", path: "/tmp" },
        ],
      }),
    ),
  );
  // The left pane is the root itself: exactly one selected "/" row.
  assert.equal((html.match(/data-side="left"/g) ?? []).length, 1, "one selected row on the left");
  assert.match(html, /data-side="left"[^>]*data-path="\/"[^>]*aria-current="true"/);
  // The right pane lists the root's subfolders.
  for (const name of ["etc", "home", "tmp"]) {
    assert.match(html, new RegExp(`data-side="right"[^>]*data-path="/${name}"`));
  }
  // No folder row exists in both panes, and "/" is that one selected row only.
  for (const path of ["/", "/etc", "/home", "/tmp"]) {
    assert.equal(
      (html.match(new RegExp(`data-path="${path}"`, "g")) ?? []).length,
      1,
      `${path} must render exactly once across the two panes`,
    );
  }
  assert.equal(paneCount(html), 2);
});
