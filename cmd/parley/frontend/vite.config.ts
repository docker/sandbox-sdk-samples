import { writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { defineConfig, Plugin } from "vite";
import react from "@vitejs/plugin-react";
import wails from "@wailsio/runtime/plugins/vite";

// main.go embeds dist/, so the directory must exist on a fresh clone, where
// it holds only a tracked .gitkeep. A build empties dist/ first: put the
// placeholder back so git does not see it deleted.
function keepDistPlaceholder(): Plugin {
  return {
    name: "keep-dist-placeholder",
    apply: "build",
    closeBundle() {
      writeFileSync(resolve(__dirname, "dist/.gitkeep"), "");
    },
  };
}

// https://vitejs.dev/config/
export default defineConfig({
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  plugins: [react(), wails("./bindings"), keepDistPlaceholder()],
  // A desktop app loads its bundle from disk: size warnings do not apply.
  build: { chunkSizeWarningLimit: 4096 },
});
