// A small context menu (right-click): the editor's navigation menu and the
// close options of tabs. Plain DOM, so any component or editor can open one.
import { iconPath } from "../components/Icon";

/** icon: an Icon name, drawn before the label; lead: a node drawn there instead (a provider logo); title: a tooltip; note: a small red aside after the label, in parentheses. */
export interface MenuItem { label: string; key?: string; icon?: string; lead?: () => Element; title?: string; note?: string; noteUntil?: string; run(): void; disabled?: boolean; danger?: boolean; /** the current pick: openGroupMenu opens with it active */ on?: boolean; /** the items of a second menu opened beside this row (run isn't used; see submenu) */ sub?: MenuEntry[]; /** openGroupMenu: a row of its group hidden until the group's `more` row is clicked */ extra?: boolean; /** openGroupMenu: the row that shows its group's `extra` rows in its place ("More models (3)"; run isn't used) */ more?: boolean; /** openGroupMenu: the `more` row's label once its group is open ("Fewer models"); clicking it puts the rows back */ less?: string; /** openGroupMenu: the `more` row's icon once its group is open */ lessIcon?: string }
/** A row of color dots (e.g. a view group's color). */
export interface MenuSwatches { swatches: { color: string; title: string; on?: boolean; run(): void }[] }
/** A collapsible group heading: items after it belong to this group until the next group or separator.
 *  action: a touch point at the heading's end that opens something else (a provider's model list in Settings). */
export interface MenuGroup { group: string; collapsed?: boolean; note?: string; noteUntil?: string; lead?: () => Element; action?: { title: string; icon?: string; run(): void } }
export type MenuEntry = MenuItem | MenuSwatches | MenuGroup | "-";

/** A row that opens its items in a second menu beside it. */
export function submenu(label: string, items: MenuEntry[], icon?: string, title?: string): MenuItem {
  return { label, icon, title, sub: items, run() {} };
}

let noteTimer: ReturnType<typeof setTimeout> | undefined;

/** Opens a menu at a point (clamped to the window). onPick runs before an item; className styles it ("menu-tiles": a grid of square tiles). */
export function openMenu(x: number, y: number, items: MenuEntry[], onPick?: () => void, className?: string) {
  closeMenu();
  const m = renderMenu(items, onPick, className);
  document.body.appendChild(m);
  expireMenuNotes(m);
  const r = m.getBoundingClientRect();
  m.style.left = Math.max(8, Math.min(x, window.innerWidth - r.width - 8)) + "px";
  m.style.top = Math.max(8, Math.min(y, window.innerHeight - r.height - 8)) + "px";
  setTimeout(() => {
    window.addEventListener("mousedown", onOutside, true);
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("blur", closeMenu);
  });
}

/** A menu's element, not yet in the page. A row with `sub` opens another one beside it (closeMenu removes them all). */
function renderMenu(items: MenuEntry[], onPick?: () => void, className?: string): HTMLElement {
  const m = document.createElement("div");
  m.className = "nav-menu" + (className ? " " + className : "");
  m.setAttribute("role", "menu");
  let child: HTMLElement | undefined;
  const closeChild = () => { child?.remove(); child = undefined; };
  for (const it of items) {
    if (it === "-") { m.appendChild(document.createElement("hr")); continue; }
    if ("swatches" in it) {
      const row = document.createElement("div");
      row.className = "menu-swatches";
      for (const sw of it.swatches) {
        const d = document.createElement("button");
        d.type = "button";
        d.title = sw.title;
        d.className = "menu-swatch" + (sw.on ? " on" : "");
        d.style.setProperty("--sw", sw.color);
        d.onmousedown = (e) => e.preventDefault();
        d.onclick = () => { closeMenu(); onPick?.(); sw.run(); };
        row.appendChild(d);
      }
      m.appendChild(row);
      continue;
    }
    if ("group" in it) continue; // group headings belong to openGroupMenu; a plain menu shows their items
    const b = document.createElement("button");
    b.type = "button";
    b.disabled = !!it.disabled;
    if (it.danger) b.className = "danger";
    if (it.title) b.title = it.title;
    b.innerHTML = `<span></span><kbd></kbd>`;
    (b.firstChild as HTMLElement).textContent = it.label;
    if (it.note) {
      const n = document.createElement("small");
      n.className = "mi-note";
      n.textContent = ` (${it.note})`;
      const until = Date.parse(it.noteUntil ?? "");
      if (Number.isFinite(until)) n.dataset.expiresAt = String(until);
      b.firstChild!.appendChild(n);
    }
    (b.lastChild as HTMLElement).textContent = it.key ?? "";
    if (it.icon) {
      const NS = "http://www.w3.org/2000/svg";
      const s = document.createElementNS(NS, "svg");
      s.setAttribute("class", "mi");
      s.setAttribute("width", "14"); s.setAttribute("height", "14"); s.setAttribute("viewBox", "0 0 24 24");
      s.setAttribute("fill", "none"); s.setAttribute("stroke", "currentColor"); s.setAttribute("stroke-width", "1.75");
      s.setAttribute("stroke-linecap", "round"); s.setAttribute("stroke-linejoin", "round"); s.setAttribute("aria-hidden", "true");
      const p = document.createElementNS(NS, "path");
      p.setAttribute("d", iconPath(it.icon));
      s.appendChild(p);
      b.prepend(s);
    } else if (it.lead) b.prepend(it.lead());
    b.onmousedown = (e) => e.preventDefault(); // keep focus and selection where they were
    if (it.sub) {
      const sub = it.sub;
      (b.lastChild as HTMLElement).textContent = "›";
      const show = () => {
        if (child?.dataset.of === it.label) return;
        closeChild();
        child = renderMenu(sub, onPick);
        child.dataset.of = it.label;
        document.body.appendChild(child);
        const r = b.getBoundingClientRect(), c = child.getBoundingClientRect();
        child.style.left = Math.max(8, Math.min(r.right - 2, window.innerWidth - c.width - 8)) + "px";
        child.style.top = Math.max(8, Math.min(r.top - 4, window.innerHeight - c.height - 8)) + "px";
      };
      b.onmouseenter = show;
      b.onclick = show;
    } else {
      b.onmouseenter = closeChild;
      b.onclick = () => { closeMenu(); onPick?.(); it.run(); };
    }
    m.appendChild(b);
  }
  return m;
}

/** Removes expired notes without closing the menu or moving the current selection. */
function expireMenuNotes(m: HTMLElement) {
  if (!m.isConnected) return;
  const now = Date.now();
  let next = Infinity;
  for (const n of m.querySelectorAll<HTMLElement>(".mi-note[data-expires-at]")) {
    const until = Number(n.dataset.expiresAt);
    if (until <= now) n.remove();
    else next = Math.min(next, until);
  }
  noteTimer = Number.isFinite(next)
    ? setTimeout(() => expireMenuNotes(m), Math.min(Math.max(1, next - now), 2_147_483_647))
    : undefined;
}

/** Like openMenu, but items are grouped under collapsible MenuGroup headings, with a search box (its placeholder `placeholder`). */
export function openGroupMenu(x: number, y: number, items: MenuEntry[], onPick?: () => void, placeholder = "Search…") {
  closeMenu();
  const m = document.createElement("div");
  m.className = "nav-menu group-menu";
  m.setAttribute("role", "menu");
  const inp = document.createElement("input");
  inp.className = "input sm search gm-search";
  inp.placeholder = placeholder;
  inp.spellcheck = false;
  m.appendChild(inp);
  const box = document.createElement("div");
  box.className = "gm-list";
  m.appendChild(box);
  type G = { head: HTMLElement; items: HTMLButtonElement[]; collapsed: boolean; seps: HTMLElement[]; extra: Set<HTMLButtonElement>; more?: HTMLButtonElement; open: boolean };
  // A group's rows with no search typed: none when folded; else its short list and the "more" row, or every row once that was clicked
  // (the "more" row stays, reading its `less` label, to fold them again).
  const fold = (g: G) => g.items.forEach((el) => { el.hidden = g.collapsed || (!g.open && g.extra.has(el)); });
  const place = (px: number, py: number) => {
    const r = m.getBoundingClientRect();
    m.style.left = Math.max(8, Math.min(px, window.innerWidth - r.width - 8)) + "px";
    m.style.top = Math.max(8, Math.min(py, window.innerHeight - r.height - 8)) + "px";
  };
  const gs: G[] = [];
  let cur: G | undefined;
  const btns: HTMLButtonElement[] = [];
  let sel: HTMLButtonElement | undefined; // the current pick
  let pend: HTMLElement[] = [];
  const NS = "http://www.w3.org/2000/svg";
  const mkSvg = (cls: string, w: number, d: string, sw = "1.75") => {
    const s = document.createElementNS(NS, "svg");
    s.setAttribute("class", cls); s.setAttribute("width", String(w)); s.setAttribute("height", String(w)); s.setAttribute("viewBox", "0 0 24 24");
    s.setAttribute("fill", "none"); s.setAttribute("stroke", "currentColor"); s.setAttribute("stroke-width", sw);
    s.setAttribute("stroke-linecap", "round"); s.setAttribute("stroke-linejoin", "round");
    const p = document.createElementNS(NS, "path"); p.setAttribute("d", d); s.appendChild(p);
    return s;
  };
  for (const it of items) {
    if (it === "-") { const hr = document.createElement("hr"); box.appendChild(hr); pend.push(hr); cur = undefined; continue; }
    if ("swatches" in it) continue;
    if ("group" in it) {
      const h = document.createElement("button");
      h.type = "button"; h.className = "menu-group" + (it.collapsed ? " collapsed" : "");
      if (it.lead) h.appendChild(it.lead());
      const lbl = document.createElement("span"); lbl.textContent = it.group;
      if (it.note) { const n = document.createElement("small"); n.className = "mi-note"; n.textContent = ` (${it.note})`; const u = Date.parse(it.noteUntil ?? ""); if (Number.isFinite(u)) n.dataset.expiresAt = String(u); lbl.appendChild(n); }
      h.appendChild(lbl);
      if (it.action) {
        const act = document.createElement("span");
        act.className = "mg-act";
        act.setAttribute("role", "button");
        act.setAttribute("tabindex", "-1");
        act.setAttribute("aria-label", it.action.title);
        act.title = it.action.title;
        act.appendChild(mkSvg("mg-act-ic", 12, iconPath(it.action.icon ?? "settings"), "2"));
        act.onmousedown = (e) => e.preventDefault();
        act.onclick = (e) => { e.preventDefault(); e.stopPropagation(); closeMenu(); it.action!.run(); };
        h.appendChild(act);
      }
      const chev = mkSvg("mg-chev", 10, iconPath(it.collapsed ? "chevR" : "chevD"), "2");
      h.appendChild(chev);
      const g: G = { head: h, items: [], collapsed: !!it.collapsed, seps: pend, extra: new Set(), open: false };
      pend = []; gs.push(g); cur = g;
      h.onmousedown = (e) => e.preventDefault();
      h.onclick = () => { g.collapsed = !g.collapsed; h.classList.toggle("collapsed"); chev.querySelector("path")!.setAttribute("d", iconPath(g.collapsed ? "chevR" : "chevD")); fold(g); };
      box.appendChild(h);
      continue;
    }
    const b = document.createElement("button");
    b.type = "button"; b.disabled = !!it.disabled;
    if (it.danger) b.className = "danger";
    if (it.title) b.title = it.title;
    b.innerHTML = `<span></span><kbd></kbd>`;
    const lbl = b.firstChild as HTMLElement;
    lbl.textContent = it.label;
    if (it.note) { const n = document.createElement("small"); n.className = "mi-note"; n.textContent = ` (${it.note})`; const u = Date.parse(it.noteUntil ?? ""); if (Number.isFinite(u)) n.dataset.expiresAt = String(u); lbl.appendChild(n); }
    (b.lastChild as HTMLElement).textContent = it.key ?? "";
    // A plain row's icon goes before its label; an expander's chevron sits at the row's end, as a group heading's does.
    if (it.icon) {
      const s = mkSvg(it.more ? "mi mi-end" : "mi", 14, iconPath(it.icon));
      s.setAttribute("aria-hidden", "true");
      if (it.more) b.replaceChild(s, b.lastChild as HTMLElement); else b.prepend(s);
    }
    else if (it.lead) b.prepend(it.lead());
    b.onmousedown = (e) => e.preventDefault();
    const grp = cur;
    // "More models (n)" keeps the menu open: the group's other rows take its place, and the same row — its `less`
    // label and icon — puts them back.
    if (it.more && grp) {
      const g = grp;
      const ico = b.querySelector("svg.mi > path");
      b.onclick = () => {
        g.open = !g.open;
        lbl.textContent = (g.open && it.less) || it.label;
        if (ico && it.icon) ico.setAttribute("d", iconPath((g.open && it.lessIcon) || it.icon));
        fold(g);
        setActive(box, g.open ? g.items.find((el) => g.extra.has(el)) : b);
        const r = m.getBoundingClientRect(); place(r.left, r.top);
      };
    }
    else b.onclick = () => { closeMenu(); onPick?.(); it.run(); };
    if (grp && !it.disabled) {
      grp.items.push(b);
      if (it.extra) grp.extra.add(b);
      if (it.more) grp.more = b;
      if (grp.collapsed || it.extra) b.hidden = true;
    }
    if (it.on && !it.disabled) sel = b;
    btns.push(b); box.appendChild(b);
  }
  const hays = btns.map((b) => (b.textContent ?? "").toLowerCase());
  const gNames = gs.map((g) => (g.head.textContent ?? "").toLowerCase());
  const refilter = () => {
    const words = inp.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
    if (!words.length) {
      btns.forEach((b) => { b.hidden = false; });
      gs.forEach((g) => { g.head.hidden = false; g.seps.forEach((s) => { s.hidden = false; }); fold(g); });
    } else {
      btns.forEach((b, i) => { if (gs.some((g) => g.items.includes(b)) || b.disabled) return; b.hidden = !words.every((w) => hays[i].includes(w)); });
      gs.forEach((g, gi) => {
        const groupMatch = words.every((w) => gNames[gi].includes(w));
        let any = false;
        g.items.forEach((el) => { const i = btns.indexOf(el); const show = el !== g.more && (groupMatch || words.every((w) => hays[i].includes(w))); el.hidden = !show; if (show) any = true; });
        g.head.hidden = !any; g.seps.forEach((s) => { s.hidden = !any; });
      });
    }
    const f = btns.find((b) => !b.hidden && !b.disabled) ?? box.querySelector<HTMLButtonElement>("button:not(:disabled):not([hidden])");
    if (f) setActive(box, f); else box.querySelector(".act")?.classList.remove("act");
  };
  inp.oninput = refilter;
  if (btns.filter((b) => !b.disabled).length <= 8) inp.hidden = true;
  document.body.appendChild(m);
  expireMenuNotes(m);
  place(x, y);
  refilter();
  // The current pick opens active (its group unfolded if folded), like a native select.
  if (sel) { const g = gs.find((x) => x.items.includes(sel!)); if (g?.collapsed) g.head.click(); setActive(box, sel); }
  inp.focus();
  setTimeout(() => { window.addEventListener("mousedown", onOutside, true); window.addEventListener("keydown", onKey, true); window.addEventListener("blur", closeMenu); });
}

/** One place in a picker: "repository.go:24", its folder, and the code on that line. */
export interface PickRow { name: string; dir?: string; preview?: string; title?: string; run(): void }

/** A small list of places near the cursor (several definitions or implementations):
 *  ↑↓ and ↩ pick, Esc closes. `more` is an extra row at the bottom ("Show in panel"). */
export function openPicker(x: number, y: number, title: string, rows: PickRow[], more?: { label: string; key?: string; run(): void }, onPick?: () => void) {
  closeMenu();
  const m = document.createElement("div");
  m.className = "nav-menu loc-pick";
  m.setAttribute("role", "listbox");
  m.setAttribute("aria-label", title);
  const h = document.createElement("div");
  h.className = "lp-h";
  h.textContent = title;
  m.appendChild(h);
  const add = (b: HTMLButtonElement, run: () => void) => {
    b.type = "button";
    b.onmousedown = (e) => e.preventDefault(); // keep the editor's focus and selection
    b.onmousemove = () => setActive(m, b);
    b.onclick = () => { closeMenu(); onPick?.(); run(); };
    m.appendChild(b);
  };
  for (const r of rows) {
    const b = document.createElement("button");
    b.className = "lp-row";
    b.setAttribute("role", "option");
    if (r.title) b.title = r.title;
    const top = document.createElement("div");
    top.className = "lp-top";
    const n = document.createElement("b");
    n.textContent = r.name;
    top.appendChild(n);
    if (r.dir) { const d = document.createElement("i"); d.textContent = r.dir; top.appendChild(d); }
    b.appendChild(top);
    if (r.preview !== undefined) { const c = document.createElement("code"); c.textContent = r.preview.trim() || " "; b.appendChild(c); }
    add(b, r.run);
  }
  if (more) {
    m.appendChild(document.createElement("hr"));
    const b = document.createElement("button");
    b.className = "lp-more";
    b.innerHTML = `<span></span><kbd></kbd>`;
    (b.firstChild as HTMLElement).textContent = more.label;
    (b.lastChild as HTMLElement).textContent = more.key ?? "";
    add(b, more.run);
  }
  document.body.appendChild(m);
  const first = m.querySelector<HTMLButtonElement>("button");
  if (first) setActive(m, first);
  const r = m.getBoundingClientRect();
  m.style.left = Math.max(8, Math.min(x, window.innerWidth - r.width - 8)) + "px";
  // Below the line when it fits, else above it.
  m.style.top = (y + r.height + 8 <= window.innerHeight ? y : Math.max(8, y - r.height - 24)) + "px";
  setTimeout(() => {
    window.addEventListener("mousedown", onOutside, true);
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("blur", closeMenu);
  });
}

/** A row of a searchable picker: `label` in bold after `dir` (faint), a `note` on the right ("recent"); `checked`: the current one (✓). */
export interface FindRow { label: string; dir?: string; note?: string; title?: string; disabled?: boolean; checked?: boolean; run(): void }

/** A picker with a search box on top, for long lists (a folder among hundreds): every word typed must show up in a
 *  row's dir + label. ↑↓ and ↩ pick, Esc closes. The rows are made once and only hidden as you type, so it stays fast.
 *  `search` false: a short list without the box (the keys still work). */
export function openFindPicker(x: number, y: number, title: string, rows: FindRow[], placeholder = "Search…", search = true) {
  closeMenu();
  const m = document.createElement("div");
  m.className = "nav-menu find-pick";
  m.setAttribute("aria-label", title);
  m.innerHTML = `<div class="lp-h"></div><input class="input sm" spellcheck="false" /><div class="fp-list" role="listbox"></div><div class="fp-empty" hidden>Nothing matches.</div>`;
  (m.firstChild as HTMLElement).textContent = title;
  const inp = m.querySelector("input")!;
  inp.placeholder = placeholder;
  inp.setAttribute("aria-label", title);
  const list = m.querySelector<HTMLElement>(".fp-list")!;
  const empty = m.querySelector<HTMLElement>(".fp-empty")!;
  const hay = rows.map((r) => `${r.dir ?? ""} ${r.label}`.toLowerCase());
  const btns = rows.map((r) => {
    const b = document.createElement("button");
    b.type = "button";
    b.setAttribute("role", "option");
    b.disabled = !!r.disabled;
    if (r.checked) { b.classList.add("on"); b.setAttribute("aria-selected", "true"); }
    if (r.title) b.title = r.title;
    b.innerHTML = `<span class="fp-path"><i></i><b></b></span><kbd></kbd>`;
    b.querySelector("i")!.textContent = r.dir ?? "";
    b.querySelector("b")!.textContent = r.label;
    b.querySelector("kbd")!.textContent = r.note ?? "";
    b.onmousedown = (e) => e.preventDefault(); // the focus stays in the box
    b.onmousemove = () => { if (!b.disabled) setActive(m, b); };
    b.onclick = () => { closeMenu(); r.run(); };
    list.appendChild(b);
    return b;
  });
  const filter = () => {
    const words = inp.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
    let first: HTMLButtonElement | undefined, shown = 0;
    btns.forEach((b, i) => {
      const show = words.every((w) => hay[i].includes(w));
      if (b.hidden === show) b.hidden = !show;
      if (show) { shown++; if (!first && !b.disabled) first = b; }
    });
    empty.hidden = shown > 0;
    if (first) setActive(m, first);
    else m.querySelector(".act")?.classList.remove("act");
  };
  inp.oninput = filter;
  if (!search) inp.remove();
  document.body.appendChild(m);
  filter();
  const r = m.getBoundingClientRect();
  m.style.left = Math.max(8, Math.min(x, window.innerWidth - r.width - 8)) + "px";
  m.style.top = Math.max(8, Math.min(y, window.innerHeight - r.height - 8)) + "px";
  if (search) inp.focus();
  setTimeout(() => {
    window.addEventListener("mousedown", onOutside, true);
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("blur", closeMenu);
  });
}

function setActive(m: Element, b: Element | null | undefined) {
  if (!b) return;
  m.querySelectorAll(".act").forEach((x) => x.classList.remove("act"));
  b.classList.add("act");
  (b as HTMLElement).scrollIntoView?.({ block: "nearest" });
}

// A mousedown in Mei's panel (answering her confirmation card) keeps the menu open: its
// ref must still be there when the click is let through (US-P41.2.2/AC2).
function onOutside(e: MouseEvent) {
  const t = e.target as HTMLElement | null;
  if (t?.closest?.(".nav-menu") || t?.closest?.("[data-mei]")) return;
  closeMenu();
}
function onKey(e: KeyboardEvent) {
  if (e.key === "Escape") { e.stopPropagation(); e.preventDefault(); closeMenu(); return; }
  // Pickers (and menus once an item is highlighted) follow the arrow keys and ↩.
  const m = document.querySelector(".nav-menu");
  if (!m || !m.querySelector(".act")) return;
  const items = [...m.querySelectorAll<HTMLButtonElement>("button:not(:disabled):not([hidden])")];
  const i = items.findIndex((b) => b.classList.contains("act"));
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.preventDefault(); e.stopPropagation();
    setActive(m, items[(i + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length]);
  } else if (e.key === "Enter" && i >= 0) {
    e.preventDefault(); e.stopPropagation();
    items[i].click();
  }
}
export function closeMenu() {
  if (noteTimer !== undefined) clearTimeout(noteTimer);
  noteTimer = undefined;
  document.querySelectorAll(".nav-menu").forEach((n) => n.remove());
  window.removeEventListener("mousedown", onOutside, true);
  window.removeEventListener("keydown", onKey, true);
  window.removeEventListener("blur", closeMenu);
}

/** The usual close options for a row of tabs. */
export function closeItems<T>(tabs: T[], at: T, o: { close(t: T): void; isDirty?(t: T): boolean; closeKey?: string; noun?: string }): (MenuItem | "-")[] {
  const i = tabs.indexOf(at);
  const others = tabs.filter((t) => t !== at);
  const right = tabs.slice(i + 1);
  const left = tabs.slice(0, i);
  const clean = o.isDirty ? tabs.filter((t) => !o.isDirty!(t)) : [];
  const all = (xs: T[]) => () => xs.forEach((t) => o.close(t));
  return [
    { label: "Close", key: o.closeKey, run: () => o.close(at) },
    { label: "Close Others", run: all(others), disabled: !others.length },
    { label: "Close to the Right", run: all(right), disabled: !right.length },
    { label: "Close to the Left", run: all(left), disabled: !left.length },
    ...(o.isDirty ? [{ label: "Close Saved", run: all(clean), disabled: !clean.length }] : []),
    "-",
    { label: `Close All${o.noun ? " " + o.noun : ""}`, run: all(tabs), danger: true },
  ];
}

/** A one-field popover (a name for a new branch or tag): resolves the text, or undefined when dismissed. */
export function askText(x: number, y: number, label: string, placeholder = "", initial = ""): Promise<string | undefined> {
  closeMenu();
  return new Promise((resolve) => {
    const m = document.createElement("div");
    m.className = "nav-menu ask-text";
    m.innerHTML = `<label></label><input class="input sm mono" /><div class="ask-hint">↩ OK · esc cancel</div>`;
    (m.firstChild as HTMLElement).textContent = label;
    const inp = m.querySelector("input")!;
    inp.placeholder = placeholder;
    inp.value = initial;
    let done = false;
    const finish = (v?: string) => {
      if (done) return;
      done = true;
      m.remove();
      window.removeEventListener("mousedown", outside, true);
      resolve(v?.trim() || undefined);
    };
    const outside = (e: MouseEvent) => { if (!m.contains(e.target as Node)) finish(); };
    inp.onkeydown = (e) => {
      if (e.key === "Enter") { e.preventDefault(); finish(inp.value); }
      if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); finish(); }
    };
    document.body.appendChild(m);
    const r = m.getBoundingClientRect();
    m.style.left = Math.max(8, Math.min(x, window.innerWidth - r.width - 8)) + "px";
    m.style.top = Math.max(8, Math.min(y, window.innerHeight - r.height - 8)) + "px";
    setTimeout(() => { inp.focus(); inp.select(); window.addEventListener("mousedown", outside, true); });
  });
}
