// The root of an SCR-DBW-… screen: dev builds carry the ID in the DOM and a
// corner badge, release builds carry neither (AGENTS.md).
import type { ReactNode } from "react";

export function Screen({ id, className, children }: { id: string; className?: string; children: ReactNode }) {
  const dev = import.meta.env.DEV;
  const attrs = dev ? { "data-screen-id": id } : {};
  return (
    <div className={"screen dbadmin-screen " + (className ?? "")} {...attrs}>
      {children}
      {dev ? <span className="dbadmin-badge">{id}</span> : null}
    </div>
  );
}

export function ServerError({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <div className="dbadmin-server-error" role="alert">
      <p>{message}</p>
      {onRetry ? <button type="button" className="btn sm" onClick={onRetry}>Try again</button> : null}
    </div>
  );
}