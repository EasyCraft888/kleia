import "reflect-metadata";

import { NestFactory } from "@nestjs/core";
import { loadEnv } from "@qualicontrol/infra";

import { AppModule } from "./app.module.js";

/**
 * Bootstrap de l'API (D-11 : le boot Nest arrive à T0-3).
 *
 * `loadEnv()` est appelé AVANT `NestFactory` : une configuration invalide doit
 * arrêter le processus tout de suite, avec la liste des variables fautives,
 * plutôt que de laisser Nest démarrer à moitié puis échouer plus loin sur un
 * message sans rapport.
 */
async function bootstrap(): Promise<void> {
  const env = loadEnv();

  const app = await NestFactory.create(AppModule);
  await app.listen(env.API_PORT);

  console.log(`[api] à l'écoute sur le port ${env.API_PORT} (${env.NODE_ENV})`);
}

bootstrap().catch((erreur: unknown) => {
  console.error(erreur instanceof Error ? erreur.message : erreur);
  process.exit(1);
});
