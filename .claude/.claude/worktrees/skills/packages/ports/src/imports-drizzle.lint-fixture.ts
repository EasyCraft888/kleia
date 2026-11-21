// Fixture de lint : une lib d'infra hors de packages/infra est INTERDITE.
// Vérifiée par `scripts/lint-guard.mjs` ; exclue de `pnpm lint` et de `pnpm typecheck`.

import { eq } from "drizzle-orm";

export const forbidden = eq;
