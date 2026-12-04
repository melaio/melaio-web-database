// The Database tool's engine badges: a simple glyph of each engine (drawn
// here, not its trademark logo) on the engine's color — d-<driver> in db.css.
import { useState } from "react";
import type { DBDriver } from "../lib/types";
import { dbIconUrl } from "../lib/dbicons";
import { driverOf } from "../store/db";

/** Stroke glyphs (24×24); ClickHouse is drawn filled below. */
const GLYPH: Partial<Record<DBDriver, string>> = {
  // an elephant's head: crown, trunk, ear, eye
  postgres: "M6 13C4.6 12 4 10.6 4 9a7 6 0 0 1 14 0c0 2.5-1 4.3-3 5.2V20h-2.5v-4.6M12 15v3.5a1.5 1.5 0 0 1-3 0M9 6.5c-1.5 1-1.5 3.5 0 4.5M15 8.5h.01",
  // a dolphin
  mysql: "M3 15c3-1 5-4 6-7 1.5-3 5-4 8-3 2 .7 3 2.2 3.5 4l1.5 1.5-2 .2c-.5 2.5-2.5 4.3-5 4.8L12 19l-1-3c-2.5.5-5.5.5-8-1zM17 8.5h.01",
  // a leaf and its stem
  mongodb: "M12 2c3 3.5 5 7 5 10.5 0 3.5-2.2 6-5 7-2.8-1-5-3.5-5-7C7 9 9 5.5 12 2zM12 6v16",
  // stacked layers
  redis: "M12 4 3 8l9 4 9-4zM3 12l9 4 9-4M3 16l9 4 9-4",
  // a magnifier over lines of text
  elasticsearch: "M10.5 3.5a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM15.5 15.5 21 21M7.5 9h6M7.5 12.5h4",
  // a feather
  sqlite: "M20 4C12 4 6 9 5 18l-1 2M20 4c0 7-4 12-11 13M20 4 8 15M15 8.5l-4.5.5M17 11.5l-4.5.3",
  // a bucket
  s3: "M4 6c0 1.7 3.6 3 8 3s8-1.3 8-3-3.6-3-8-3-8 1.3-8 3zM4 6l2 13c.3 1.2 2.8 2 6 2s5.7-.8 6-2l2-13",
};

/** An engine's badge — its logo (public/dbicons, from dbx) when there is one, else the glyph on its color.
 *  product: the catalog product (Supabase, ClickHouse Cloud…) whose logo wins over the engine's; big: the Start page's and the picker's. */
export function DriverIcon({ driver, product, big }: { driver?: DBDriver; product?: string; big?: boolean }) {
  const d = driverOf(driver);
  const src = dbIconUrl(product) ?? dbIconUrl(d.v);
  const [broken, setBroken] = useState<string>(); // the logo that didn't load: the glyph instead
  if (src && broken !== src) return (
    <span className={"dbx-drv logo" + (big ? " big" : "")} title={d.label}>
      <img src={src} alt="" aria-hidden="true" draggable={false} onError={() => setBroken(src)} />
    </span>
  );
  return (
    <span className={"dbx-drv d-" + d.v + (big ? " big" : "")} title={d.label}>
      <svg viewBox="0 0 24 24" aria-hidden="true">
        {d.v === "clickhouse" ? (
          <g fill="currentColor"><rect x="3" y="4" width="2.6" height="16" rx=".4" /><rect x="7.4" y="4" width="2.6" height="16" rx=".4" /><rect x="11.8" y="4" width="2.6" height="16" rx=".4" /><rect x="16.2" y="4" width="2.6" height="16" rx=".4" /><rect x="20.6" y="10.5" width="2.4" height="3" rx=".4" /></g>
        ) : <path d={GLYPH[d.v]} fill="none" stroke="currentColor" strokeWidth={2} strokeLinecap="round" strokeLinejoin="round" />}
      </svg>
    </span>
  );
}
