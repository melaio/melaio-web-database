// US-P111.4.1/AC4: the Groups page's list, filtered by name, topic and state and sorted by lag.
import type { KafkaGroup } from "./types";

export type GroupSort = "name" | "lag-desc" | "lag-asc";
export const GROUP_SORT: { value: GroupSort; label: string }[] = [{ value: "name", label: "By name" }, { value: "lag-desc", label: "Most lag first" }, { value: "lag-asc", label: "Least lag first" }];

/** The states the list holds, for its state filter ("unknown": a group without one). */
export const groupStates = (list: KafkaGroup[]) => Array.from(new Set(list.map((g) => g.state || "unknown"))).sort();

/** The groups shown: q matches a name or one of its topics, state "" is every state; "name" keeps the server's order. */
export function shownGroups(list: KafkaGroup[], q: string, state: string, sort: GroupSort): KafkaGroup[] {
  const needle = q.trim().toLowerCase();
  const shown = list.filter((g) => (!needle || g.name.toLowerCase().includes(needle) || g.topics.some((t) => t.toLowerCase().includes(needle))) && (!state || (g.state || "unknown") === state));
  if (sort !== "name") shown.sort((a, b) => (sort === "lag-desc" ? b.lag - a.lag : a.lag - b.lag) || a.name.localeCompare(b.name));
  return shown;
}
