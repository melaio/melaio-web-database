import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "@fontsource/nunito/400.css";
import "@fontsource/nunito/500.css";
import "@fontsource/nunito/600.css";
import "@fontsource/nunito/700.css";
import "@fontsource/nunito/800.css";
import "@fontsource/roboto-mono/400.css";
import "@fontsource/roboto-mono/500.css";
import "./styles/ui.css";
import "./styles/themes.css";
import "./styles/responsive.css";
import "./styles/db-only.css";
import { App } from "./DatabaseApp";
import { useApp } from "./store/shell";

// The web build runs in a browser, not the app's window: no traffic lights.
document.documentElement.dataset.runtime = "web";

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);

// The screen audit (scripts/e2e-audit.mjs) drives the dev build through these.
if (import.meta.env.DEV) Object.assign(window, { __app: useApp });
