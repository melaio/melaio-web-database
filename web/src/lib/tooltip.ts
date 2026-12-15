// App-wide tooltips. The browser's native `title` tooltips come late or not at all, so any element with a `title`
// gets a styled one (.gm-tip in ui.css) on hover after a short delay. While it is hovered its title is blank (no double
// tooltip); it comes back when the pointer leaves or presses, unless React changed or removed it meanwhile.

const DELAY = 450;
let tip: HTMLDivElement | null = null;
let timer = 0;
let owner: HTMLElement | null = null;
let ownerTitle = "";

function el(): HTMLDivElement {
  if (!tip) {
    tip = document.createElement("div");
    tip.className = "gm-tip";
    tip.setAttribute("role", "tooltip");
    document.body.appendChild(tip);
  }
  return tip;
}

function hide() {
  clearTimeout(timer);
  tip?.classList.remove("on");
  if (owner?.getAttribute("title") === "") owner.setAttribute("title", ownerTitle);
  owner = null;
}

function show(target: HTMLElement) {
  const now = target.getAttribute("title");
  if (!target.isConnected || now === null) { hide(); return; }
  if (now) { // changed since the pointer came in
    ownerTitle = now;
    target.setAttribute("title", "");
  }
  const t = el();
  t.textContent = ownerTitle.trim();
  t.classList.add("on");
  const r = target.getBoundingClientRect();
  const w = t.offsetWidth, h = t.offsetHeight;
  const x = Math.max(6, Math.min(r.left + r.width / 2 - w / 2, window.innerWidth - w - 6));
  let y = r.bottom + 6;
  if (y + h > window.innerHeight - 6) y = r.top - h - 6; // flip above near the bottom edge
  t.style.left = `${Math.round(x)}px`;
  t.style.top = `${Math.round(Math.max(6, y))}px`;
}

function onOver(e: PointerEvent) {
  if (owner && !owner.isConnected) hide(); // removed under the pointer: no pointerout came
  const target = (e.target as Element | null)?.closest?.<HTMLElement>("[title]");
  if (!target || target === owner) return;
  hide();
  const text = target.getAttribute("title") ?? "";
  if (!text.trim()) return;
  owner = target;
  ownerTitle = text;
  target.setAttribute("title", "");
  timer = window.setTimeout(() => { if (owner === target) show(target); }, DELAY);
}

function onOut(e: PointerEvent) {
  if (!owner) return;
  const to = e.relatedTarget as Node | null;
  if (to && owner.contains(to)) return;
  hide();
}

let installed = false;
export function installTooltips() {
  if (installed) return;
  installed = true;
  document.addEventListener("pointerover", onOver, true);
  document.addEventListener("pointerout", onOut, true);
  for (const ev of ["pointerdown", "keydown", "wheel", "blur"]) window.addEventListener(ev, hide, { capture: true, passive: true });
}
