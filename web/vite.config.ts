import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { fileURLToPath } from "node:url";

// The vendored desktop app, with its Wails bridge replaced by melaio-web-db's HTTP
// runtime (src/lib/wails-http.ts). The rest is the desktop's own config.
export default defineConfig(({ mode }) => ({
  plugins: [react()],
  resolve: { alias: { "@wailsio/runtime": fileURLToPath(new URL("./src/lib/wails-http.ts", import.meta.url)) } },
  build: { outDir: mode === "development" ? "dist-dev" : "dist", emptyOutDir: true, target: "safari16" },
  worker: { format: "es" },
  server: { host: "127.0.0.1", port: 9245, strictPort: true, fs: { allow: [".."] } },
}));
