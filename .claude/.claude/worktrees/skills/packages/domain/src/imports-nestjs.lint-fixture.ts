// Fixture de lint : domain -> NestJS est INTERDIT (paquet pur).
// Vérifiée par `scripts/lint-guard.mjs` ; exclue de `pnpm lint` et de `pnpm typecheck`.

import { Injectable } from "@nestjs/common";

export const forbidden = Injectable;
