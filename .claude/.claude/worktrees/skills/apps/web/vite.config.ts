import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [react()],
  server: {
    // Port fixe : `pnpm dev` lance les deux fronts en parallèle, et sans cela
    // Vite dérive silencieusement sur le port suivant — l'URL dépendrait de
    // l'ordre de démarrage. `strictPort` fait échouer clairement si le port
    // est déjà pris, plutôt que de servir l'app à une adresse inattendue.
    port: 5173,
    strictPort: true,
  },
});
