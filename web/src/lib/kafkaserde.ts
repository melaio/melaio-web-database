// US-P111.2.2: the formats a Kafka key or value is read as and sent as, and
// each topic's choice, remembered for the next time it's opened (AC6). The
// same file in Melaio One and on the web.
import type { KafkaPublishReq, KafkaSchemaPick } from "./types";

/** What Messages, Live and a message's detail read a key or value as (AC1). */
export const READ_FORMATS: { value: string; label: string }[] = [
  { value: "auto", label: "Auto" }, { value: "string", label: "String" }, { value: "json", label: "JSON" },
  { value: "avro", label: "Avro (SR)" }, { value: "protobuf", label: "Protobuf (SR)" }, { value: "protobuf-file", label: "Protobuf (file .proto)" },
  { value: "json-schema", label: "JSON Schema (SR)" }, { value: "msgpack", label: "MsgPack" }, { value: "cbor", label: "CBOR" },
  { value: "hex", label: "Hex" }, { value: "base64", label: "Base64" }, { value: "int32", label: "Int32" }, { value: "int64", label: "Int64" },
  { value: "uint32", label: "UInt32" }, { value: "uint64", label: "UInt64" }, { value: "double", label: "Double" }, { value: "uuid", label: "UUID" },
];

/** What Publish sends a key or value as (AC4). */
export const SEND_FORMATS: { value: string; label: string }[] = [
  { value: "string", label: "String" }, { value: "json", label: "JSON" }, { value: "avro", label: "Avro" },
  { value: "protobuf", label: "Protobuf" }, { value: "json-schema", label: "JSON Schema" },
];

export const formatLabel = (f?: string) => READ_FORMATS.find((x) => x.value === f)?.label ?? f ?? "";
export const needsSchema = (f?: string) => f === "avro" || f === "protobuf" || f === "json-schema";

/** How Publish sends the key or the value: a format and, with a registry, the subject's version (unset: the latest). */
export interface SendSide { format?: string; subject?: string; version?: number; message?: string }
export interface SendPrefs { key?: SendSide; value?: SendSide }

/** read: how a topic's messages are read (KafkaSerde); send: how Publish sends to it (SendPrefs). */
export type PrefKind = "read" | "send";
const prefKey = (kind: PrefKind, conn: string, topic: string) => `melaio.kafka.serde.${kind}:${conn}:${topic.trim()}`;

export function loadPref<T extends object>(kind: PrefKind, conn: string, topic: string): T {
  if (!topic.trim()) return {} as T;
  try {
    const v: unknown = JSON.parse(localStorage.getItem(prefKey(kind, conn, topic)) ?? "{}");
    return (v && typeof v === "object" ? v : {}) as T;
  } catch { return {} as T; }
}

export function savePref(kind: PrefKind, conn: string, topic: string, v: object) {
  if (!topic.trim()) return;
  try { localStorage.setItem(prefKey(kind, conn, topic), JSON.stringify(v)); } catch { /* storage off or full */ }
}

/** A publish request's format fields for what was picked. */
export function sendFields(p: SendPrefs): Pick<KafkaPublishReq, "keyFormat" | "keySchema" | "valueFormat" | "valueSchema"> {
  const pick = (s?: SendSide): KafkaSchemaPick | undefined =>
    s && needsSchema(s.format) ? { subject: s.subject?.trim() ?? "", version: s.version || undefined, message: s.message?.trim() || undefined } : undefined;
  return { keyFormat: p.key?.format, keySchema: pick(p.key), valueFormat: p.value?.format, valueSchema: pick(p.value) };
}
