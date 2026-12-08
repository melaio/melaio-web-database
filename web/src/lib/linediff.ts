// A line diff of two texts (longest common subsequence), for the Schema
// Registry page's diff of two versions (US-P111.2.1 AC2). The lines both share
// at the start and the end stay out of the table, so only what changed costs;
// past MAX cells it shows one side removed and the other added.
export interface DiffLine { op: " " | "+" | "-"; text: string }

const MAX = 4_000_000;

export function lineDiff(a: string, b: string): DiffLine[] {
  const x = a.split("\n"), y = b.split("\n");
  let s = 0;
  while (s < x.length && s < y.length && x[s] === y[s]) s++;
  let ex = x.length, ey = y.length;
  while (ex > s && ey > s && x[ex - 1] === y[ey - 1]) { ex--; ey--; }
  const head = x.slice(0, s).map((text): DiffLine => ({ op: " ", text }));
  const tail = x.slice(ex).map((text): DiffLine => ({ op: " ", text }));
  const xs = x.slice(s, ex), ys = y.slice(s, ey);
  const n = xs.length, m = ys.length;
  const mid: DiffLine[] = [];
  if (n * m > MAX) {
    for (const text of xs) mid.push({ op: "-", text });
    for (const text of ys) mid.push({ op: "+", text });
    return [...head, ...mid, ...tail];
  }
  const L = Array.from({ length: n + 1 }, () => new Uint32Array(m + 1));
  for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--) L[i][j] = xs[i] === ys[j] ? L[i + 1][j + 1] + 1 : Math.max(L[i + 1][j], L[i][j + 1]);
  let i = 0, j = 0;
  while (i < n && j < m) {
    if (xs[i] === ys[j]) { mid.push({ op: " ", text: xs[i] }); i++; j++; }
    else if (L[i + 1][j] >= L[i][j + 1]) mid.push({ op: "-", text: xs[i++] });
    else mid.push({ op: "+", text: ys[j++] });
  }
  while (i < n) mid.push({ op: "-", text: xs[i++] });
  while (j < m) mid.push({ op: "+", text: ys[j++] });
  return [...head, ...mid, ...tail];
}
