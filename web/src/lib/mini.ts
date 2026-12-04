// Detaching an item out of a tool — a Database tab or connection, a file in Beefile,
// an SSH session in the terminal, a Beepost tab, a note or a page, a Logs recording,
// a Beesketch or Beegram board, a BeeDesign design — into a window of its own (windows.go):
// small, always on top, and only that item. The window it left keeps the rest.
import { Events } from "@wailsio/runtime";

/** What a mini window shows: its tool's screen and the one item of it (JSON in the URL). */
export interface MiniItem { kind: string; [k: string]: unknown }

/**
 * Opens `item` in a mini window of its own. `tool` is the tool's kind ("db",
 * "beefile", "terminal", "beepost", "notes", "pages", "logs", "beesketch",
 * "d2board", "beedesign"), `name` the window's title, `view` the screen it opens
 * and `item` what it shows. `move` takes the item out of this window — run once
 * the other window's event is out.
 */
export function openMiniItem(tool: string, name: string, view: unknown, item: MiniItem, at: { x: number; y: number }, move?: () => void) {
  void Promise.resolve(Events.Emit("gm:tear-off", { tab: "tool:" + tool, mini: true, name, view: JSON.stringify(view), item: JSON.stringify(item), x: at.x, y: at.y }))
    .then(() => move?.())
    .catch(() => undefined);
}
