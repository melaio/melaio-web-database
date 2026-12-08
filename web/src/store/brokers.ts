// Message brokers in the Database tool: their connections, which ones are
// open, and the page each one shows. A connection opens as a Database tab
// (useDB.openBroker).
import { create } from "zustand";
import { api, errMsg } from "../lib/ipc";
import type { BrokerDriver, BrokerInfo, DBDriver, VaultEntry } from "../lib/types";

/** Kafka: topics … cluster; NATS: streams, kv, publish, live, server. */
export type BrokerPage = "topics" | "groups" | "messages" | "publish" | "live" | "cluster" | "security" | "schemas" | "connect" | "ksqldb" | "redpanda" | "streams" | "kv" | "server"
  | "overview" | "queues" | "exchanges" | "connections"; // RabbitMQ (with publish, live)

export const BROKERS: { v: BrokerDriver; label: string; port: number; ready: boolean; blurb: string }[] = [
  { v: "kafka", label: "Kafka", port: 9092, ready: true, blurb: "Topics, partitions, configs, consumer groups and lag — Redpanda too" },
  { v: "nats", label: "NATS", port: 4222, ready: true, blurb: "Subjects, JetStream streams and consumers, key-value buckets" },
  { v: "rabbitmq", label: "RabbitMQ", port: 5672, ready: true, blurb: "Queues and their messages, exchanges, bindings, connections" },
];
export const brokerOf = (d?: string) => BROKERS.find((b) => b.v === d) ?? BROKERS[0];
/** A broker entry's broker (VaultEntry.driver is typed for the Database tool's engines). */
export const driverOfEntry = (e: Partial<VaultEntry>) => (e.driver as string | undefined) as BrokerDriver | undefined;
export const asDriver = (d: BrokerDriver) => d as string as DBDriver;
export const brokerConns = (list: VaultEntry[]) => list.filter((e) => e.kind === "broker");

export type BrokerConnState = { status: "connecting" } | { status: "open"; info: BrokerInfo } | { status: "error"; error: string };

interface BrokerState {
  conns: Record<string, BrokerConnState>;
  /** The page each connection shows. */
  pages: Record<string, BrokerPage>;
  /** The connection in the editor (new: no id). */
  editing?: Partial<VaultEntry>;
  edit(e?: Partial<VaultEntry>): void;
  setPage(id: string, p: BrokerPage): void;
  /** Opens a saved connection; false when it couldn't (its state says why). */
  connect(id: string): Promise<boolean>;
  disconnect(id: string): Promise<void>;
}

export const useBrokers = create<BrokerState>((set, get) => ({
  conns: {},
  pages: {},
  edit: (editing) => set({ editing }),
  setPage: (id, p) => set((s) => ({ pages: { ...s.pages, [id]: p } })),
  async connect(id) {
    if (get().conns[id]?.status === "open") return true;
    set((s) => ({ conns: { ...s.conns, [id]: { status: "connecting" } } }));
    try {
      const info = await api.brokerOpen(id);
      set((s) => ({ conns: { ...s.conns, [id]: { status: "open", info } } }));
      return true;
    } catch (e) {
      set((s) => ({ conns: { ...s.conns, [id]: { status: "error", error: errMsg(e) } } }));
      return false;
    }
  },
  async disconnect(id) {
    await api.brokerClose(id).catch(() => undefined);
    set((s) => {
      const conns = { ...s.conns };
      delete conns[id];
      return { conns };
    });
  },
}));
