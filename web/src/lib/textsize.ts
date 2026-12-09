// The interface's text size, kept in this browser like the light or dark look (lib/theme.ts).
// It sets --fs and the sizes derived from it on <html>; --u (ui.css) follows --fs, so control
// heights grow with the text. index.html applies the saved size before the first paint.
// The Display settings dialog (components/DisplaySettings.tsx) changes it.

const KEY = "melaio.textSize";
export const TEXT_SIZE_DEFAULT = 14.5;
export const TEXT_SIZE_MIN = 12;
export const TEXT_SIZE_MAX = 20;
const STEP = 0.5;

const clamp = (n: number) => Math.min(TEXT_SIZE_MAX, Math.max(TEXT_SIZE_MIN, Math.round(n / STEP) * STEP));

function read(): number {
  try {
    const n = Number(localStorage.getItem(KEY));
    if (Number.isFinite(n) && n > 0) return clamp(n);
  } catch { /* storage off: the default */ }
  return TEXT_SIZE_DEFAULT;
}

let size = read();

/** Puts the size on <html>: the body text, the smaller sizes and the mono size one step apart, as ui.css has them. */
export function applyTextSize(px: number = size) {
  const s = document.documentElement.style;
  s.setProperty("--fs", `${px}px`);
  s.setProperty("--fs-sm", `${px - 1}px`);
  s.setProperty("--fs-xs", `${px - 2}px`);
  s.setProperty("--fs-mono", `${px - 1.5}px`);
}

/** Sets the size at once and for the next visit; the default is not stored, so a later default applies. */
export function setTextSize(px: number) {
  size = clamp(px);
  applyTextSize(size);
  try {
    if (size === TEXT_SIZE_DEFAULT) localStorage.removeItem(KEY);
    else localStorage.setItem(KEY, String(size));
  } catch { /* private mode: this page only */ }
}

/** The saved text size (px). */
export const getTextSize = () => size;

// The sidebar tree's row spacing: the padding above and below each node (db.css .dbx-node).
const TREE_KEY = "melaio.treeSpacing";
export const TREE_SPACING_DEFAULT = 3;
export const TREE_SPACING_MIN = 0;
export const TREE_SPACING_MAX = 10;

const clampTree = (n: number) => Math.min(TREE_SPACING_MAX, Math.max(TREE_SPACING_MIN, Math.round(n)));

function readTree(): number {
  try {
    const v = localStorage.getItem(TREE_KEY);
    const n = v == null ? NaN : Number(v);
    if (Number.isFinite(n)) return clampTree(n);
  } catch { /* storage off: the default */ }
  return TREE_SPACING_DEFAULT;
}

let tree = readTree();

/** Puts the sidebar spacing on <html> as --dbx-tree-py. */
export function applyTreeSpacing(px: number = tree) {
  document.documentElement.style.setProperty("--dbx-tree-py", `${px}px`);
}

/** Sets the sidebar spacing at once and for the next visit; the default is not stored. */
export function setTreeSpacing(px: number) {
  tree = clampTree(px);
  applyTreeSpacing(tree);
  try {
    if (tree === TREE_SPACING_DEFAULT) localStorage.removeItem(TREE_KEY);
    else localStorage.setItem(TREE_KEY, String(tree));
  } catch { /* private mode: this page only */ }
}

/** The saved sidebar spacing (px). */
export const getTreeSpacing = () => tree;
