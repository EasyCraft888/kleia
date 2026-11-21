import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [react()],
  server: {
    // Voir apps/web/vite.config.ts : ports fixes pour que `pnpm dev` serve
    // toujours chaque front à la même adresse.
    port: 5174,
    strictPort: true,
  },
});
