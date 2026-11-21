// Fixture de lint : un front -> infra est INTERDIT.
// Vérifiée par `scripts/lint-guard.mjs` ; exclue de `pnpm lint` et de `pnpm typecheck`.

import { drizzleUnitOfWork } from "@qualicontrol/infra";

export const forbidden = drizzleUnitOfWork;
