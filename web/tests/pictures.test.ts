// Pictures without a browser: the types, the sizes, the limits, what a file
// becomes before it is sent, and the line about a model that cannot read them.
import test from "node:test";
import assert from "node:assert/strict";

import { modelChoices, pictureBlock } from "../src/composer.ts";
import { buildConversation } from "../src/conversation.ts";
import { beginTurn, setOptimisticUser } from "../src/live.ts";
import { MAX_PICTURE_BYTES, WRONG_TYPE, fittingSize, pastesFiles, pictureName, pictureType, readPicture, storedPictures } from "../src/pictures.ts";
import type { Picture } from "../src/pictures.ts";
import type { ModelInfo, SessionDetail } from "../src/types.ts";

const bytes = (text: string): Uint8Array<ArrayBuffer> => Uint8Array.from(text, (char) => char.charCodeAt(0));
const PNG = bytes("\x89PNG\r\n\x1a\nrest");
const JPEG = bytes("\xff\xd8\xff\xe0rest of it");

test("the first bytes give the type of a picture, not its name", () => {
  assert.equal(pictureType(PNG), "image/png");
  assert.equal(pictureType(JPEG), "image/jpeg");
  assert.equal(pictureType(bytes("GIF89a......")), "image/gif");
  assert.equal(pictureType(bytes("RIFF\x01\x02\x03\x04WEBPVP8 ")), "image/webp");
  for (const other of ["<svg xmlns=", "RIFF\x01\x02\x03\x04WAVE", "%PDF-1.7", ""]) {
    assert.equal(pictureType(bytes(other)), null);
  }
});

test("a picture is scaled down to 2048 on its long side, and never up", () => {
  assert.deepEqual(fittingSize(4096, 1024), { width: 2048, height: 512 });
  assert.deepEqual(fittingSize(3000, 4000), { width: 1536, height: 2048 });
  assert.deepEqual(fittingSize(640, 480), { width: 640, height: 480 });
  assert.deepEqual(fittingSize(20000, 1), { width: 2048, height: 1 });
});

test("the name keeps to the new type", () => {
  assert.equal(pictureName("a.b.GIF", "image/png"), "a.b.png");
  assert.equal(pictureName("photo.jpeg", "image/jpeg"), "photo.jpeg");
  assert.equal(pictureName("big.png", "image/jpeg"), "big.jpg");
  assert.equal(pictureName("", "image/png"), "picture.png");
});

test("a paste takes the files, but the text of an office program", () => {
  assert.equal(pastesFiles(["Files"]), true);
  assert.equal(pastesFiles(["text/html", "Files"]), true);
  assert.equal(pastesFiles(["text/plain", "text/html", "Files"]), false);
  assert.equal(pastesFiles(["text/plain"]), false);
});

/** browser stands in for the canvas; sizes are the bytes of each encoding. */
async function inBrowser<T>(size: readonly [number, number], sizes: Readonly<Record<string, number>>, run: (log: string[]) => Promise<T>): Promise<T> {
  const log: string[] = [];
  const context = { drawImage: (_from: unknown, _x: number, _y: number, w: number, h: number) => log.push(`draw ${w}x${h}`), fillRect: () => log.push("white") };
  const parts = {
    createImageBitmap: async (_file: unknown, options: { imageOrientation?: string }) => {
      log.push(options.imageOrientation ?? "");
      return { width: size[0], height: size[1], close: () => undefined };
    },
    document: {
      createElement: () => ({
        getContext: () => context,
        toBlob: (done: (blob: Blob) => void, type: string) => {
          log.push(type);
          done(new Blob([new Uint8Array(sizes[type] ?? 10)], { type }));
        },
      }),
    },
    FileReader: class {
      result = "data:x";
      onload: () => void = () => undefined;
      readAsDataURL(): void {
        queueMicrotask(() => this.onload());
      }
    },
  };
  const names = Object.keys(parts);
  const before = names.map((name) => Object.getOwnPropertyDescriptor(globalThis, name));
  Object.assign(globalThis, parts);
  try {
    return await run(log);
  } finally {
    names.forEach((name, index) => {
      const old = before[index];
      delete (globalThis as Record<string, unknown>)[name];
      if (old !== undefined) {
        Object.defineProperty(globalThis, name, old);
      }
    });
  }
}

test("every picture is drawn and encoded again: JPEG stays JPEG, the rest is PNG", async () => {
  await inBrowser([800, 600], {}, async (log) => {
    const photo = await readPicture(new File([JPEG], "photo.jpg"));
    assert.deepEqual([photo.name, photo.blob.type, photo.width, photo.height, photo.src], ["photo.jpg", "image/jpeg", 800, 600, "data:x"]);
    assert.deepEqual(log, ["from-image", "draw 800x600", "image/jpeg"], "also when the size fits, and turned by its EXIF data");
  });
  await inBrowser([4096, 2048], {}, async (log) => {
    const moving = await readPicture(new File([bytes("GIF89a......")], "moving.gif"));
    assert.deepEqual([moving.name, moving.blob.type, moving.width, moving.height], ["moving.png", "image/png", 2048, 1024]);
    assert.ok(log.includes("draw 2048x1024"));
  });
});

test("a PNG above 8 MB becomes a JPEG, and a larger JPEG is refused", async () => {
  await inBrowser([100, 100], { "image/png": MAX_PICTURE_BYTES + 1 }, async (log) => {
    const big = await readPicture(new File([PNG], "big.png"));
    assert.deepEqual([big.name, big.blob.type], ["big.jpg", "image/jpeg"]);
    assert.deepEqual(log.slice(-3), ["image/png", "white", "image/jpeg"]);
  });
  await inBrowser([100, 100], { "image/jpeg": MAX_PICTURE_BYTES + 1 }, async () => {
    await assert.rejects(readPicture(new File([JPEG], "big.jpg")), { message: "A picture can have at most 8 MB." });
  });
});

test("a file that is no picture, or a broken one, says so in one sentence", async () => {
  await assert.rejects(readPicture(new File(["<svg/>"], "a.png")), { message: WRONG_TYPE });
  await inBrowser([1, 1], {}, async () => {
    (globalThis as Record<string, unknown>)["createImageBitmap"] = async () => {
      throw new Error("decode");
    };
    await assert.rejects(readPicture(new File([PNG], "broken.png")), { message: "broken.png could not be read." });
  });
});

const model = (name: string, more: Partial<ModelInfo> = {}): ModelInfo => ({ name, model: name, remote: true, status: "up", ...more });

test("the line about a model that cannot read pictures names one that can", () => {
  const blind = model("deepseek-v4-pro");
  const down = model("a", { vision: true, status: "offline" });
  const up = model("deepseek-flash", { vision: true });
  assert.equal(pictureBlock([blind, up], up), null);
  assert.deepEqual(pictureBlock([blind, down, up], blind), {
    text: "deepseek-v4-pro cannot read pictures",
    use: { value: "deepseek-flash", name: "deepseek-flash" },
  });
  assert.equal(pictureBlock([blind, down], blind)?.use?.value, "a");
  assert.deepEqual(pictureBlock([blind], blind), { text: "deepseek-v4-pro cannot read pictures. Set vision for a model in Settings.", use: null });
  assert.deepEqual(modelChoices([blind, up, down]).map((choice) => choice.note), ["Remote.", "Remote. Reads pictures.", "Remote. Reads pictures. Offline."]);
});

const stored = { hash: "ab12", type: "image/png", name: "header.png", width: 1200, height: 800 };
const session = {
  id: "s/1",
  messages: [
    { seq: 1, role: "user", content: "Like this", attachments: [stored, { hash: "../x" }, null] },
    { seq: 2, role: "assistant", content: "Done", html: null, tool_calls: null },
  ],
} as unknown as SessionDetail;

test("a stored message shows its pictures from the route of its session", () => {
  assert.deepEqual(storedPictures("s1", undefined), []);
  assert.deepEqual(buildConversation({ session, turnActive: false, now: 0 })[0]?.pictures, [
    { src: "/api/sessions/s%2F1/pictures/ab12", name: "header.png", width: 1200, height: 800 },
  ]);
});

test("a message that was just sent shows the pictures of the page", () => {
  const sent: Picture = { src: "data:x", name: "new.png", width: 10, height: 20, blob: new Blob([]) };
  const live = setOptimisticUser(beginTurn("s/1", 0), "And this", [sent]);
  const turns = buildConversation({ session, live, turnActive: true, now: 0 });
  assert.deepEqual(turns.map((turn) => turn.pictures?.map((picture) => picture.name)), [["header.png"], ["new.png"]]);
});
