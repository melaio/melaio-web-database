// A file a screen hands the person: the name dialog, the bytes, and the note that says where it went. A drawing
// written as SVG is drawn once more as a PNG for what wants a picture (the database's diagram, the D2 board).
import { api } from "./ipc";
import { useApp } from "../store/shell";

/** A text file the person names; `encoding` "latin-1" writes text as bytes, one per char (a PNG). */
export async function saveExport(name: string, text: string, encoding = "utf-8") {
  try {
    const path = await api.saveTextFileAs(name, "");
    if (!path) return;
    await api.writeLooseFile(path, text, encoding, 0, true);
    useApp.getState().notify(`Exported ${path.split("/").pop()}`, [{ label: "Show in Finder", run: () => void api.showInFinder(path) }]);
  } catch (e) { useApp.getState().fail(e); }
}

/** An SVG drawn as a PNG (2x, less for a huge drawing), as bytes — one char per byte. Its size is the image's own:
 *  the SVG's width and height, when none is given. */
export async function svgToPng(svg: string, w?: number, h?: number): Promise<string> {
  const img = new Image();
  img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg);
  await img.decode();
  const W = w || img.naturalWidth, H = h || img.naturalHeight;
  const scale = Math.min(2, Math.sqrt(16e6 / (W * H)));
  const cv = document.createElement("canvas");
  cv.width = Math.round(W * scale); cv.height = Math.round(H * scale);
  const g = cv.getContext("2d");
  if (!g) throw new Error("Can't draw the PNG — export as SVG instead.");
  g.scale(scale, scale);
  g.drawImage(img, 0, 0, W, H);
  const blob = await new Promise<Blob>((ok, bad) => cv.toBlob((b) => (b ? ok(b) : bad(new Error("The diagram is too big for a PNG — export as SVG instead."))), "image/png"));
  return blobBytes(blob);
}

/** A blob's bytes as a string, one char per byte: what saveExport writes with "latin-1". */
export async function blobBytes(blob: Blob): Promise<string> {
  const bytes = new Uint8Array(await blob.arrayBuffer());
  let s = "";
  for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode(...Array.from(bytes.subarray(i, i + 0x8000)));
  return s;
}
