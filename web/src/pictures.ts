// Pictures in messages: the limits, how a file becomes a picture that can be
// sent, and the pictures of a stored message.

import { apiFetch } from "./key.ts";
import type { Attachment } from "./types.ts";

export const MAX_PICTURES = 6;
export const MAX_PICTURE_BYTES = 8 * 1024 * 1024;
/** A picture is scaled down to this on its long side. */
export const MAX_PICTURE_SIDE = 2048;
/** The accept list of the file input. */
export const PICTURE_TYPES = "image/png,image/jpeg,image/gif,image/webp";

export const WRONG_TYPE = "Only PNG, JPEG, GIF and WebP pictures can be sent.";
export const TOO_MANY = `At most ${MAX_PICTURES} pictures in one message.`;
export const TEXT_NEEDED = "Write a few words about the picture before you send it.";

const JPEG = "image/jpeg";
const PNG = "image/png";

/** A picture on the page. A side of 0 is not known. */
export interface ShownPicture {
  /** A data: URL, or the route of a stored picture. */
  readonly src: string;
  readonly name: string;
  readonly width: number;
  readonly height: number;
}

/** A picture in the message box, ready to be sent. */
export interface Picture extends ShownPicture {
  readonly blob: Blob;
}

/** pictureType is the type of a picture by its first bytes, or null. The name does not count. */
export function pictureType(head: Uint8Array): string | null {
  const text = String.fromCharCode(...head.subarray(0, 12));
  if (text.startsWith("\x89PNG\r\n\x1a\n")) {
    return PNG;
  }
  if (text.startsWith("\xff\xd8\xff")) {
    return JPEG;
  }
  if (text.startsWith("GIF87a") || text.startsWith("GIF89a")) {
    return "image/gif";
  }
  return text.startsWith("RIFF") && text.slice(8, 12) === "WEBP" ? "image/webp" : null;
}

/** fittingSize scales a size down to the limit; a smaller one stays. */
export function fittingSize(width: number, height: number): { readonly width: number; readonly height: number } {
  const scale = Math.min(1, MAX_PICTURE_SIDE / Math.max(width, height));
  return { width: Math.max(1, Math.round(width * scale)), height: Math.max(1, Math.round(height * scale)) };
}

/** pictureName keeps the name of the file with the ending of its new type. */
export function pictureName(name: string, type: string): string {
  const base = name.replace(/\.(?:png|jpe?g|jfif|gif|webp)$/i, "").trim();
  const ending = type === JPEG ? (/\.jpeg$/i.test(name) ? ".jpeg" : ".jpg") : ".png";
  return (base.length > 0 ? base : "picture") + ending;
}

/**
 * pastesFiles says that a paste means its files. An office program puts a
 * picture of the copied text beside the text; then the text counts.
 */
export function pastesFiles(types: readonly string[]): boolean {
  return types.includes("Files") && !(types.includes("text/plain") && types.includes("text/html"));
}

function encode(canvas: HTMLCanvasElement, type: string): Promise<Blob | null> {
  return new Promise((resolve) => {
    canvas.toBlob(resolve, type, 0.92);
  });
}

function dataURL(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result));
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(blob);
  });
}

/**
 * readPicture draws a file again and encodes the result, also when its size
 * fits: only the pixels go on, not the place and the camera of a photo. It
 * throws an Error whose message is a sentence for the user.
 */
export async function readPicture(file: File): Promise<Picture> {
  const unreadable = new Error(`${file.name.length > 0 ? file.name : "This picture"} could not be read.`);
  const head = await file.slice(0, 12).arrayBuffer().catch(() => {
    throw unreadable;
  });
  const source = pictureType(new Uint8Array(head));
  if (source === null) {
    throw new Error(WRONG_TYPE);
  }
  // The first frame of a GIF, and a photo turned the way it is meant to be seen.
  const bitmap = await createImageBitmap(file, { imageOrientation: "from-image" }).catch(() => {
    throw unreadable;
  });
  const { width, height } = fittingSize(bitmap.width, bitmap.height);
  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  const context = canvas.getContext("2d");
  if (context === null) {
    bitmap.close();
    throw unreadable;
  }
  context.imageSmoothingQuality = "high";
  context.drawImage(bitmap, 0, 0, width, height);
  bitmap.close();
  let blob = await encode(canvas, source === JPEG ? JPEG : PNG);
  if (blob !== null && blob.size > MAX_PICTURE_BYTES && source !== JPEG) {
    // JPEG knows no transparency; without this it would become black.
    context.globalCompositeOperation = "destination-over";
    context.fillStyle = "white";
    context.fillRect(0, 0, width, height);
    blob = await encode(canvas, JPEG);
  }
  if (blob === null) {
    throw unreadable;
  }
  if (blob.size > MAX_PICTURE_BYTES) {
    throw new Error("A picture can have at most 8 MB.");
  }
  return { src: await dataURL(blob), name: pictureName(file.name, blob.type), width, height, blob };
}

/** storedPictures are the pictures of a stored message, with their route. */
export function storedPictures(sessionId: string, attachments: unknown): readonly ShownPicture[] {
  const side = (value: unknown): number => (typeof value === "number" && value > 0 ? value : 0);
  return (Array.isArray(attachments) ? (attachments as readonly unknown[]) : []).flatMap((entry) => {
    const { hash, name, width, height } = (entry ?? {}) as Partial<Attachment>;
    return typeof hash === "string" && /^[0-9a-f]+$/.test(hash)
      ? [
          {
            src: `/api/sessions/${encodeURIComponent(sessionId)}/pictures/${hash}`,
            name: typeof name === "string" && name.length > 0 ? name : "picture",
            width: side(width),
            height: side(height),
          },
        ]
      : [];
  });
}

/** pictureData is a stored picture as a data: URL. An <img> cannot send the key. */
export async function pictureData(route: string): Promise<string> {
  const response = await apiFetch(route);
  if (!response.ok) {
    throw new Error("The picture could not be read.");
  }
  return dataURL(await response.blob());
}

/** loadPictures reads stored pictures back, to send their message again. */
export async function loadPictures(stored: readonly ShownPicture[]): Promise<readonly Picture[]> {
  return Promise.all(
    stored.map(async (picture) => {
      const response = await apiFetch(picture.src);
      if (!response.ok) {
        throw new Error("The pictures of this message could not be read.");
      }
      return { ...picture, blob: await response.blob() };
    }),
  );
}
