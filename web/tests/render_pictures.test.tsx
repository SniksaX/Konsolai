// Pictures in the message box and in the chat, and how they are sent.
import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ApiClient, ApiError } from "../src/api";
import { Composer } from "../src/components/Composer";
import { MenuButton } from "../src/components/Menu";
import { PictureDialog } from "../src/components/Pictures";
import { TurnView } from "../src/components/TurnView";
import type { TurnViewProps } from "../src/components/TurnView";
import { buildConversation } from "../src/conversation";
import { TEXT_NEEDED, TOO_MANY } from "../src/pictures";
import type { Picture } from "../src/pictures";
import type { Bootstrap, ModelInfo, SessionDetail } from "../src/types";
import { call, probe } from "./probe";
import type { AnyElement } from "./probe";

type Props = Parameters<typeof Composer>[0];

const nothing = (): void => undefined;
const BLIND: ModelInfo = { name: "main", model: "deepseek-v4-pro", remote: true, status: "up", vision: false };
const SEES: ModelInfo = { name: "eyes", model: "deepseek-flash", remote: true, status: "up", vision: true };

const picture = (name: string): Picture => ({ src: `data:image/png;base64,${name}`, name: `${name}.png`, width: 1200, height: 800, blob: new Blob([name], { type: "image/png" }) });

function props(more: Partial<Props> = {}): Props {
  return {
    bootstrap: { models: [SEES, BLIND] } as unknown as Bootstrap,
    disabled: false, active: false, stopping: false, approvalMode: "ask",
    onApprovalChange: nothing, onSend: nothing, onStop: nothing, ...more,
  };
}

const render = (more: Partial<Props> = {}): string => renderToString(<Composer {...props(more)} />).replaceAll("<!-- -->", "");
const labelled = (all: AnyElement[], label: string): AnyElement | undefined => all.find((element) => element.props["aria-label"] === label);

test("the picture button takes only the four types", () => {
  const html = render();
  assert.match(html, /<input type="file" accept="image\/png,image\/jpeg,image\/gif,image\/webp" multiple=""/);
  assert.match(html, /<button[^>]*aria-label="Add a picture"/);
  assert.doesNotMatch(html, /composer__pictures|<img/);
  assert.match(render({ disabled: true, active: true }), /<button[^>]*aria-label="Add a picture"[^>]*disabled=""/);
  assert.doesNotMatch(render({ takesPictures: false, initialPictures: [picture("a")] }), /Add a picture|<img|type="file"/);
});

test("the pictures stand above the text, each with its remove button", () => {
  const initialPictures = [picture("a"), picture("b")];
  const html = render({ initialPictures });
  assert.ok(html.indexOf('alt="b.png"') < html.indexOf("<textarea"));
  assert.match(html, /<img class="picture-thumb" src="data:image\/png;base64,a" alt="a.png" width="1200" height="800"/);
  const after = probe(Composer, props({ initialPictures }), (all) => call(labelled(all, "Remove a.png"), "onClick"));
  assert.doesNotMatch(after, /alt="a.png"/);
  assert.match(after, /alt="b.png"/);
});

test("Send gives the text and its pictures, and empties the box; without pictures it is as before", () => {
  const sent: unknown[][] = [];
  const onSend = (...parts: unknown[]): void => void sent.push(parts);
  const initialPictures = [picture("a")];
  const after = probe(Composer, props({ initialPictures, initialText: "Like this ", onSend }), (all) => call(labelled(all, "Send"), "onClick"));
  assert.doesNotMatch(after, /<img|Like this/);
  probe(Composer, props({ initialText: "Hello", onSend }), (all) => call(labelled(all, "Send"), "onClick"));
  assert.deepEqual(sent, [["Like this", "eyes", initialPictures], ["Hello", "eyes"]]);
});

test("a picture needs a text", () => {
  const sent: unknown[] = [];
  const after = probe(Composer, props({ initialPictures: [picture("a")], onSend: () => void sent.push(1) }), (all) => call(labelled(all, "Send"), "onClick"));
  assert.equal(sent.length, 0);
  assert.ok(after.includes(TEXT_NEEDED));
  assert.match(after, /alt="a.png"/);
});

test("a model without vision: one line above the box, a button for another model, and no Send", () => {
  const box = { initialPictures: [picture("a")], initialText: "Like this" };
  const html = render({ ...box, chosen: "main" });
  assert.match(html, /<p class="composer-line composer-line--action" role="status">.*deepseek-v4-pro cannot read pictures<button[^>]*>Use deepseek-flash<\/button><\/p>/);
  assert.ok(html.indexOf("cannot read pictures") < html.indexOf("<textarea"));
  assert.match(html, /<button[^>]*aria-label="Send"[^>]*disabled=""/);
  const sent: unknown[] = [];
  const picked: string[] = [];
  probe(Composer, props({ ...box, chosen: "main", onSend: () => void sent.push(1), onChoose: (model) => void picked.push(model) }), (all) => {
    call(all.find((element) => element.type === "textarea"), "onKeyDown", { key: "Enter", shiftKey: false, preventDefault: nothing });
    call(all.find((element) => element.props["className"] === "button button--small"), "onClick");
  });
  assert.deepEqual([sent, picked], [[], ["eyes"]]);
  const alone = render({ ...box, models: [BLIND] });
  assert.match(alone, /deepseek-v4-pro cannot read pictures\. Set vision for a model in Settings\./);
  assert.doesNotMatch(alone, />Use /);
  // Without a picture the model does not matter.
  assert.doesNotMatch(render({ initialText: "Hello", chosen: "main" }), /cannot read pictures/);
});

test("the model menu says which model reads pictures", () => {
  probe(Composer, props(), (all) => {
    const menu = all.find((element) => element.type === MenuButton && element.props["label"] === "Model");
    assert.deepEqual((menu?.props["choices"] as { note: string }[]).map((choice) => choice.note), ["Remote. Reads pictures.", "Remote."]);
  });
});

const dropped = (count: number, more: Record<string, unknown> = {}): Record<string, unknown> => ({
  preventDefault: nothing,
  dataTransfer: { types: ["Files"], files: Array.from({ length: count }, () => new File(["x"], "x.png")), dropEffect: "" },
  ...more,
});
const boxOf = (all: AnyElement[]): AnyElement | undefined => all.find((element) => element.props["onDrop"] !== undefined);

test("a file over the box shows that it can be dropped, and a message has 6 pictures at most", () => {
  assert.match(probe(Composer, props(), (all) => call(boxOf(all), "onDragOver", dropped(1))), /class="composer composer--drop"/);
  const busy = dropped(1);
  assert.doesNotMatch(probe(Composer, props({ disabled: true }), (all) => call(boxOf(all), "onDragOver", busy)), /composer--drop/);
  assert.equal((busy["dataTransfer"] as { dropEffect: string }).dropEffect, "none");
  const text = { preventDefault: () => assert.fail("a dropped text stays with the browser"), dataTransfer: { types: ["text/plain"] } };
  assert.doesNotMatch(probe(Composer, props(), (all) => call(boxOf(all), "onDragOver", text)), /composer--drop/);
  const full = ["a", "b", "c", "d", "e", "f"].map(picture);
  assert.ok(probe(Composer, props({ initialPictures: full }), (all) => call(boxOf(all), "onDrop", dropped(1))).includes(TOO_MANY));
});

const attachment = { hash: "ab12", type: "image/png", name: "header.png", width: 1200, height: 800 };

test("a message shows its pictures with their size, and a click opens one", () => {
  const session = { id: "s1", messages: [{ seq: 1, role: "user", content: "Like this", attachments: [attachment] }] } as unknown as SessionDetail;
  const turn = buildConversation({ session, turnActive: false, now: 0 })[0];
  const html = renderToString(React.createElement(TurnView, {
    turn, index: 0, agents: [], hasOlder: false, approvalMode: "ask", regenerating: false, regenerateUnavailable: false,
    onRegenerate: nothing, copyValue: nothing, liveTurnCards: null, storedLeading: () => null, workNotes: [], linkProps: {},
  } as unknown as TurnViewProps));
  assert.match(html, /<button[^>]*title="Open header.png"><img class="picture-thumb" src="\/api\/sessions\/s1\/pictures\/ab12" alt="header.png" width="1200" height="800"/);
  assert.ok(html.indexOf("<img") < html.indexOf("Like this"));
  const large = renderToString(<PictureDialog picture={{ src: "/p", name: "header.png", width: 0, height: 0 }} onClose={nothing} />);
  assert.match(large, /role="dialog"[\s\S]*header\.png[\s\S]*<img class="picture-large" src="\/p" alt="header.png"\/>/);
});

test("a turn with pictures goes as a form, one without them as the same JSON", async () => {
  const requests: RequestInit[] = [];
  let answer = (): Response => Response.json({ turn_id: "t", session_id: "s" });
  const before = globalThis.fetch;
  globalThis.fetch = async (_path, init) => {
    requests.push(init ?? {});
    return answer();
  };
  try {
    const client = new ApiClient();
    await client.createTurn({ text: "Hello" });
    await client.createTurn({ text: "Like this", model: "eyes" }, [picture("a"), picture("b")]);
    answer = () => Response.json({ error: { code: "no_vision", message: "deepseek-v4-pro cannot read pictures" } }, { status: 400 });
    await assert.rejects(client.createTurn({ text: "x" }, [picture("a")]), (error: unknown) => error instanceof ApiError && error.code === "no_vision" && error.message === "deepseek-v4-pro cannot read pictures");
  } finally {
    globalThis.fetch = before;
  }
  assert.equal(requests[0]?.body, '{"text":"Hello"}');
  assert.equal((requests[0]?.headers as Record<string, string>)["Content-Type"], "application/json");
  const form = requests[1]?.body as FormData;
  assert.deepEqual([...form.keys()], ["request", "picture", "picture"]);
  assert.equal(form.get("request"), '{"text":"Like this","model":"eyes"}');
  assert.deepEqual((form.getAll("picture") as File[]).map((file) => file.name), ["a.png", "b.png"]);
  // The browser adds the boundary, so the page must not set the type.
  assert.equal("Content-Type" in (requests[1]?.headers as object), false);
  assert.equal(requests[1]?.credentials, "same-origin");
});
