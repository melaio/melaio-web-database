// One field for every secret (passwords, tokens, API keys, passphrases): dots until shown, the same Show and
// Copy buttons everywhere. A saved one (Keychain / Vault) is read only when shown or copied.
// Dots come from the `masked` class, not type="password": see the note on .input.masked in ui.css.
import { useState, type InputHTMLAttributes, type ReactNode, type Ref } from "react";
import { Icon } from "./Icon";
import { useApp } from "../store/shell";
import { copyCleared } from "../store/conns";

type InputAttrs = Omit<InputHTMLAttributes<HTMLInputElement>, "value" | "onChange" | "type" | "size" | "children">;

export function SecretField({ value, onChange, saved, load, what = "secret", size, inputRef, className, style, children, placeholder, ...input }: InputAttrs & {
  value: string;
  onChange(v: string): void;
  /** one is saved already: the field may stay empty */ saved?: boolean;
  /** reads the saved one: Show puts it in the field, Copy copies it without showing it */ load?(): Promise<string>;
  /** names it in the "Copied …" note */ what?: string;
  size?: "sm";
  inputRef?: Ref<HTMLInputElement>;
  /** more buttons after Copy */ children?: ReactNode;
}) {
  const [show, setShow] = useState(false);
  const [busy, setBusy] = useState(false);
  const fromSaved = !value && !!saved && !!load;
  const read = async (then: (s: string) => unknown) => {
    setBusy(true);
    try { await then(await load!()); } catch (e) { useApp.getState().fail(e); } finally { setBusy(false); }
  };
  const toggle = () => {
    if (!show && fromSaved) void read((s) => { onChange(s); setShow(true); });
    else setShow(!show);
  };
  const copy = () => {
    if (value) void copyCleared(value, what);
    else if (fromSaved) void read((s) => copyCleared(s, what));
  };
  const btn = "btn ghost icon " + (size === "sm" ? "xs" : "sm");
  return (
    <div className={"vault-secret" + (className ? " " + className : "")} style={style}>
      <input spellCheck={false} autoComplete="off" {...input} ref={inputRef} type="text"
        className={"input mono" + (size === "sm" ? " sm" : "") + (show ? "" : " masked")}
        value={value} placeholder={placeholder ?? (saved ? "•••••••• saved — type to replace" : undefined)}
        onChange={(e) => onChange(e.target.value)} />
      <button type="button" className={btn} disabled={busy} title={show ? "Hide" : fromSaved ? "Show the saved one" : "Show"} onClick={toggle}>
        <Icon name="eye" size={12} />
      </button>
      <button type="button" className={btn} disabled={busy || (!value && !fromSaved)}
        title={fromSaved ? "Copy the saved one without showing it (cleared from the clipboard in 30 s)" : "Copy (cleared from the clipboard in 30 s)"} onClick={copy}>
        <Icon name="copy" size={12} />
      </button>
      {children}
    </div>
  );
}
