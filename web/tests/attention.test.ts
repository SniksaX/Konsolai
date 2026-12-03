// WEB-24 F11: attention visuals, favicon/title and the ding preference/player.

import test from "node:test";
import assert from "node:assert/strict";

import {
  attentionVisual,
  BASE_FAVICON_HREF,
  canvasColorResolver,
  createDingPlayer,
  DING_STORAGE_KEY,
  faviconHref,
  readDingEnabled,
  resolveAttentionPalette,
  rgbToHex,
  shouldDing,
  titleWithPrefix,
  writeDingEnabled,
} from "../src/attention.ts";
import type { AttentionInput, AttentionPalette, ColorResolver } from "../src/attention.ts";

// WEB-27 P5: colours are supplied by the theme palette, never hard-coded.
const PALETTE: AttentionPalette = {
  question: "palette-warn",
  error: "palette-bad",
  working: "palette-ok",
  ink: "palette-ink",
  accent: "palette-accent",
  brandEnd: "palette-brand-end",
  brandFg: "palette-brand-fg",
};
const INPUT = { questionWaiting: false, failed: false, connectionLost: false, working: false } as const;
function visual(input: AttentionInput) {
  return attentionVisual(input, PALETTE);
}
import type { AudioContextLike } from "../src/attention.ts";

test("F11 the attention state maps to one palette color and title prefix", () => {
  assert.deepEqual(visual(INPUT), {
    tone: "idle",
    color: null,
    titlePrefix: "",
    label: "idle",
  });
  assert.equal(visual({ ...INPUT, questionWaiting: true, working: true }).tone, "question");
  assert.equal(visual({ ...INPUT, questionWaiting: true, failed: true, working: true }).tone, "error");
  assert.equal(visual({ ...INPUT, connectionLost: true, working: true }).tone, "error");
  assert.equal(visual({ ...INPUT, working: true }).tone, "working");
  assert.equal(visual({ ...INPUT, questionWaiting: true }).color, PALETTE.question);
  assert.equal(visual({ ...INPUT, failed: true }).color, PALETTE.error);
  assert.equal(visual({ ...INPUT, working: true }).color, PALETTE.working);
  // Title carries the prefix only while something needs attention.
  const idle = visual(INPUT);
  const question = visual({ ...INPUT, questionWaiting: true });
  assert.equal(titleWithPrefix(idle.titlePrefix, "Fix the retry"), "Fix the retry");
  assert.equal(titleWithPrefix(question.titlePrefix, "Fix the retry"), "● Fix the retry");
  assert.equal(titleWithPrefix(question.titlePrefix, "   "), "● Konsolai");
});

test("T4 the idle favicon is the generated palette-coloured K, not the served file", () => {
  const idle = visual(INPUT);
  const href = faviconHref(idle, PALETTE);
  assert.match(href, /^data:image\/svg\+xml,/, "idle must follow the theme palette");
  const decoded = decodeURIComponent(href);
  assert.match(decoded, /id="konsolai-k"/);
  assert.match(decoded, /palette-accent/);
  assert.match(decoded, /palette-brand-end/);
  assert.match(decoded, /palette-brand-fg/);
  assert.match(decoded, /<rect x="2" y="2" width="60" height="60" rx="14"/);
  // Unresolved colours fall back to the served icon instead of inventing one.
  assert.equal(faviconHref(idle, { ...PALETTE, accent: "currentColor" }), BASE_FAVICON_HREF);
  assert.equal(faviconHref(idle, { ...PALETTE, brandFg: "" }), BASE_FAVICON_HREF);
});

test("F11 the favicon is a palette-coloured badge while something needs attention", () => {
  const idle = visual(INPUT);
  void idle;
  const question = visual({ ...INPUT, questionWaiting: true });
  const error = visual({ ...INPUT, failed: true });
  const working = visual({ ...INPUT, working: true });
  for (const [state, color] of [
    [question, PALETTE.question],
    [error, PALETTE.error],
    [working, PALETTE.working],
  ] as const) {
    const href = faviconHref(state, PALETTE);
    assert.match(href, /^data:image\/svg\+xml,/);
    const decoded = decodeURIComponent(href);
    assert.match(decoded, new RegExp(`stop-color="${color}"`));
    assert.match(decoded, new RegExp(`fill="${PALETTE.ink}"`));
  }
  // WEB-27 P5: the badge carries the shared Konsolai pixel prompt mark.
  assert.match(decodeURIComponent(faviconHref(question, PALETTE)), /id="konsolai-k"/);
  assert.match(decodeURIComponent(faviconHref(error, PALETTE)), /data-mark="konsolai-k"/);
  assert.equal((decodeURIComponent(faviconHref(question, PALETTE)).match(/<rect/g) ?? []).length >= 8, true);
});

// ---- WEB-28 Q14: resolved colours only (no color-mix()/var() in the badge) ----

/** fakePaintDocument is a 1x1 canvas + probe element document for the resolver. */
function fakePaintDocument(pixel: readonly [number, number, number, number], computed: string): Document {
  const context = {
    fillStyle: "",
    clearRect() {},
    fillRect() {},
    getImageData() {
      return { data: new Uint8ClampedArray([...pixel]) };
    },
  };
  const canvas = { width: 0, height: 0, getContext: (kind: string) => (kind === "2d" ? context : null) };
  const probe = { style: { setProperty() {} } };
  return {
    createElement: (tag: string) => (tag === "canvas" ? canvas : probe),
    body: { appendChild() {} },
    defaultView: { getComputedStyle: () => ({ color: computed }) },
  } as unknown as Document;
}

test("Q14: rgbToHex normalizes the canvas pixel to #rrggbb", () => {
  assert.equal(rgbToHex(255, 160, 51), "#ffa033");
  assert.equal(rgbToHex(0, 0, 0), "#000000");
  assert.equal(rgbToHex(255, 255, 255), "#ffffff");
  // Canvas bytes are already 0-255, but round/clamp defensively.
  assert.equal(rgbToHex(255.4, -3, 300), "#ff00ff");
});

test("Q14: canvasColorResolver paints the variable and reads the sRGB pixel", () => {
  const resolver: ColorResolver = canvasColorResolver(fakePaintDocument([255, 160, 51, 255], "rgb(255, 160, 51)"));
  assert.equal(resolver("--warn"), "#ffa033");
  // A transparent pixel (unset variable / inherited colour) is "unresolved".
  const transparent = canvasColorResolver(fakePaintDocument([0, 0, 0, 0], "rgba(0, 0, 0, 0)"));
  assert.equal(transparent("--warn"), "");
  // Only custom-property names are probed.
  assert.equal(resolver("color"), "");
});

test("Q14: resolveAttentionPalette uses the resolver and keeps currentColor as fallback", () => {
  const hexes: Record<string, string> = {
    "--warn": "#ffd166",
    "--bad": "#ff6b6b",
    "--ok": "#7bd88f",
    "--bg": "#1a1005",
  };
  const palette = resolveAttentionPalette((name) => hexes[name] ?? "");
  assert.deepEqual(palette, { question: "#ffd166", error: "#ff6b6b", working: "#7bd88f", ink: "#1a1005" });
  const missing = resolveAttentionPalette(() => "");
  assert.deepEqual(missing, { question: "currentColor", error: "currentColor", working: "currentColor", ink: "currentColor" });
});

test("Q14: unresolved CSS text never reaches the tab badge data URI", () => {
  const unresolved = resolveAttentionPalette((name) =>
    name === "--warn"
      ? "color-mix(in srgb, #FFA033 84%, #FFFAF0)"
      : name === "--bad"
        ? "var(--bad)"
        : name === "--ok"
          ? "rgb(123, 216, 143)"
          : "",
  );
  assert.equal(unresolved.question, "currentColor", "a color-mix() string leaked into the palette");
  assert.equal(unresolved.error, "currentColor", "a var() string leaked into the palette");
  // rgb() is already resolved and stays.
  assert.equal(unresolved.working, "rgb(123, 216, 143)");
  assert.equal(unresolved.ink, "currentColor");
  const question = attentionVisual({ ...INPUT, questionWaiting: true }, unresolved);
  const decoded = decodeURIComponent(faviconHref(question, unresolved));
  assert.doesNotMatch(decoded, /color-mix|var\(/, "the badge data URI still carries unresolved CSS text");
  const resolved = resolveAttentionPalette((name) => ({ "--warn": "#ffd166", "--bg": "#1a1005" })[name] ?? "");
  const resolvedBadge = decodeURIComponent(faviconHref(attentionVisual({ ...INPUT, questionWaiting: true }, resolved), resolved));
  assert.match(resolvedBadge, /stop-color="#ffd166"/);
  assert.match(resolvedBadge, /fill="#1a1005"/);
  assert.match(resolvedBadge, /id="konsolai-k"/);
});

test("F11 the ding plays once per question id and respects the saved switch", () => {
  assert.equal(shouldDing("q1", null, true), true);
  assert.equal(shouldDing("q1", "q1", true), false);
  assert.equal(shouldDing("q2", "q1", true), true);
  assert.equal(shouldDing("q1", null, false), false);
  assert.equal(shouldDing(null, null, true), false);
  assert.equal(shouldDing("", null, true), false);

  const values = new Map<string, string>();
  const storage = {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => {
      values.set(key, value);
    },
  };
  assert.equal(readDingEnabled(storage), true, "on by default");
  writeDingEnabled(storage, false);
  assert.equal(values.get(DING_STORAGE_KEY), "off");
  assert.equal(readDingEnabled(storage), false);
  writeDingEnabled(storage, true);
  assert.equal(readDingEnabled(storage), true);
  assert.equal(readDingEnabled(null), true);
  const broken = {
    getItem: () => {
      throw new Error("blocked");
    },
    setItem: () => {
      throw new Error("blocked");
    },
  };
  assert.equal(readDingEnabled(broken), true);
  writeDingEnabled(broken, false); // must not throw
});

function fakeContext(): { context: AudioContextLike; events: string[]; setState: (state: string) => void } {
  const events: string[] = [];
  let state = "suspended";
  const context: AudioContextLike = {
    get state() {
      return state;
    },
    currentTime: 10,
    destination: { id: "destination" },
    async resume() {
      events.push("resume");
      state = "running";
    },
    createOscillator() {
      events.push("oscillator");
      return {
        type: "sine",
        frequency: { setValueAtTime: (value: number) => events.push(`freq:${value}`) },
        connect: () => undefined,
        start: (at: number) => events.push(`start:${at}`),
        stop: (at: number) => events.push(`stop:${at}`),
      };
    },
    createGain() {
      events.push("gain");
      return {
        gain: {
          setValueAtTime: () => undefined,
          exponentialRampToValueAtTime: () => undefined,
        },
        connect: () => undefined,
      };
    },
  };
  return {
    context,
    events,
    setState: (next: string) => {
      state = next;
    },
  };
}

test("F11 the player waits for a gesture, queues one tone and never throws", async () => {
  const fake = fakeContext();
  const player = createDingPlayer(() => fake.context);
  // Before the gesture there is no tone; the request is queued.
  assert.equal(player.play("question"), false);
  assert.equal(fake.events.includes("oscillator"), false);
  assert.equal(await player.unlock(), true);
  assert.equal(fake.events.includes("resume"), true);
  assert.equal(fake.events.filter((event) => event === "oscillator").length, 1, "the queued tone plays on unlock");
  // After unlock a tone plays immediately.
  assert.equal(player.play("error"), true);
  assert.equal(fake.events.filter((event) => event === "oscillator").length, 2);
  assert.equal(fake.events.some((event) => event === "freq:320"), true);
  // A missing/failed context never throws at the page.
  const broken = createDingPlayer(() => {
    throw new Error("no audio");
  });
  assert.equal(broken.play("question"), false);
  assert.equal(await broken.unlock(), false);
});
