// Images from the phone. The terminal can't take an image, so each one is
// uploaded (POST /api/upload) and its saved path goes at the end of the
// prompt; the agent reads the file.

/** The longest edge an image is sent at; a phone screenshot fits as it is. */
export const MAX_SIDE = 2560;

/**
 * Redraws an image picked on the phone: rotated as the photo says, at most
 * MAX_SIDE on its long edge, and with nothing but pixels (a photo's location
 * and camera details stay on the phone). A PNG (a screenshot) stays a PNG;
 * anything else becomes a JPEG.
 */
export async function prepareImage(file: Blob): Promise<Blob> {
  const bitmap = await createImageBitmap(file, { imageOrientation: "from-image" });
  try {
    const scale = Math.min(1, MAX_SIDE / Math.max(bitmap.width, bitmap.height));
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, Math.round(bitmap.width * scale));
    canvas.height = Math.max(1, Math.round(bitmap.height * scale));
    const ctx = canvas.getContext("2d");
    if (!ctx) throw new Error("no canvas");
    ctx.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
    const type = file.type === "image/png" ? "image/png" : "image/jpeg";
    return await new Promise<Blob>((resolve, reject) =>
      canvas.toBlob((b) => (b ? resolve(b) : reject(new Error("couldn't encode"))), type, 0.9),
    );
  } finally {
    bitmap.close();
  }
}

export type UploadResult = { ok: true; path: string } | { ok: false; message: string };

/** Uploads a prepared image for paneId's next prompt. */
export async function uploadImage(paneId: string, image: Blob): Promise<UploadResult> {
  let res: Response;
  try {
    res = await fetch(`/api/upload?pane_id=${encodeURIComponent(paneId)}`, {
      method: "POST",
      headers: { "Content-Type": image.type },
      body: image,
    });
  } catch {
    return { ok: false, message: "Couldn’t reach the server." };
  }
  let body: { ok?: boolean; path?: string; code?: string } = {};
  try {
    body = await res.json();
  } catch {
    // Not the server's JSON: said below by the status.
  }
  if (res.ok && body.ok && body.path) return { ok: true, path: body.path };
  return { ok: false, message: uploadErrorText(body.code) };
}

function uploadErrorText(code: string | undefined): string {
  switch (code) {
    case "too_long":
      return "That image is over 10 MB.";
    case "invalid_request":
      return "That isn’t an image it can send.";
    case "forbidden":
      return "View only: you can’t send images.";
    case "read_only":
      return "This server is read-only.";
    case "not_found":
      return "That agent has gone.";
    default:
      return "The image didn’t upload.";
  }
}

/** The prompt: the typed text, then the images' paths. */
export function withImages(text: string, paths: string[]): string {
  return [text.trim(), ...paths].filter(Boolean).join(" ");
}

// An uploaded image's path: …/uploads/ and the server's random name.
const UPLOAD_PATH = /(?:\/[^\s/]+)+\/uploads\/[a-z2-7]{16}\.(?:png|jpg)/g;

/** Text for display: each uploaded image's path reads "[image]". */
export function imageText(text: string): string {
  return text.replace(UPLOAD_PATH, "[image]");
}
