// WEB-24 F11: attention visuals, favicon/title and the ding preference/player.

import test from "node:test";
import assert from "node:assert/strict";

import {
  attentionVisual,
  BASE_FAVICON_HREF,
  createDingPlayer,
  DING_STORAGE_KEY,
  faviconHref,
  readDingEnabled,
  shouldDing,
  titleWithPrefix,
  writeDingEnabled,
} from "../src/attention.ts";
import type { AudioContextLike } from "../src/attention.ts";

test("F11 the attention state maps to one color and title prefix", () => {
  assert.deepEqual(attentionVisual({ questionWaiting: false, failed: false, connectionLost: false, working: false }), {
    tone: "idle",
    color: null,
    titlePrefix: "",
    label: "idle",
  });
  assert.equal(attentionVisual({ questionWaiting: true, failed: false, connectionLost: false, working: true }).tone, "question");
  assert.equal(attentionVisual({ questionWaiting: true, failed: true, connectionLost: false, working: true }).tone, "error");
  assert.equal(attentionVisual({ questionWaiting: false, failed: false, connectionLost: true, working: true }).tone, "error");
  assert.equal(attentionVisual({ questionWaiting: false, failed: false, connectionLost: false, working: true }).tone, "working");
  // Title carries the prefix only while something needs attention.
  const idle = attentionVisual({ questionWaiting: false, failed: false, connectionLost: false, working: false });
  const question = attentionVisual({ questionWaiting: true, failed: false, connectionLost: false, working: false });
  assert.equal(titleWithPrefix(idle.titlePrefix, "Fix the retry"), "Fix the retry");
  assert.equal(titleWithPrefix(question.titlePrefix, "Fix the retry"), "● Fix the retry");
  assert.equal(titleWithPrefix(question.titlePrefix, "   "), "● Konsolai");
});

test("F11 the favicon is the served icon when idle, a data badge otherwise", () => {
  const idle = attentionVisual({ questionWaiting: false, failed: false, connectionLost: false, working: false });
  assert.equal(faviconHref(idle), BASE_FAVICON_HREF);
  const question = attentionVisual({ questionWaiting: true, failed: false, connectionLost: false, working: false });
  const error = attentionVisual({ questionWaiting: false, failed: true, connectionLost: false, working: false });
  const working = attentionVisual({ questionWaiting: false, failed: false, connectionLost: false, working: true });
  for (const visual of [question, error, working]) {
    const href = faviconHref(visual);
    assert.match(href, /^data:image\/svg\+xml,/);
    assert.equal(href.includes("f59e0b") || href.includes("ef4444") || href.includes("22c55e"), true);
  }
  // WEB-27 P5: the badge carries the shared Konsolai pixel prompt mark.
  assert.match(decodeURIComponent(faviconHref(question)), /id="konsolai-prompt"/);
  assert.match(decodeURIComponent(faviconHref(error)), /data-mark="konsolai-prompt"/);
  assert.equal((decodeURIComponent(faviconHref(question)).match(/<rect/g) ?? []).length >= 8, true);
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
