// A photo made ready to send. A phone takes one of twelve megapixels and writes into the file where
// and when it was taken; on the screens here a fifth of the points is as good, and the place is
// nobody's business. Drawn anew, the photo is the right way up, smaller, and has nothing else in it.

// SIDE is the most points a photo sent has along its longer side: what a label needs to be read
// when the photo is of a whole rack.
export const SIDE = 2560;

// A screenshot or a drawing stays a PNG, in which its letters stay sharp, up to this size.
const PNG_BYTES = 3 << 20;

// sizeFor is how large a photo of w by h is sent: never larger than it is.
export function sizeFor(w: number, h: number, side = SIDE): { w: number; h: number } {
  const by = Math.min(1, side / Math.max(w, h));
  return { w: Math.max(1, Math.round(w * by)), h: Math.max(1, Math.round(h * by)) };
}

const asFile = (c: HTMLCanvasElement, type: string, quality?: number) => new Promise<Blob | null>((done) => c.toBlob(done, type, quality));

// shrink draws a file anew as a photo to send. It fails for a file the browser cannot draw.
export async function shrink(file: Blob): Promise<Blob> {
  // Turned as the camera was held, which a canvas would not do by itself.
  const picture = await createImageBitmap(file, { imageOrientation: "from-image" });
  const { w, h } = sizeFor(picture.width, picture.height);
  const canvas = document.createElement("canvas");
  canvas.width = w;
  canvas.height = h;
  const draw = canvas.getContext("2d")!;
  draw.imageSmoothingQuality = "high";
  // Clear parts are white, as on paper: a JPEG has none and would make them black.
  draw.fillStyle = "#fff";
  draw.fillRect(0, 0, w, h);
  draw.drawImage(picture, 0, 0, w, h);
  picture.close();
  if (file.type === "image/png") {
    const sharp = await asFile(canvas, "image/png");
    if (sharp && sharp.size <= PNG_BYTES) return sharp;
  }
  const photo = await asFile(canvas, "image/jpeg", 0.85);
  if (!photo) throw new Error("the browser did not write the picture");
  return photo;
}
