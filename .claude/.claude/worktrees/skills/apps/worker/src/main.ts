import "reflect-metadata";

import { NestFactory } from "@nestjs/core";
import { loadEnv } from "@qualicontrol/infra";

import { WorkerModule } from "./worker.module.js";

/**
 * Bootstrap du worker : contexte Nest **standalone**, sans serveur HTTP (D-12).
 *
 * Comme pour l'API, `loadEnv()` s'exécute avant tout le reste : la même
 * configuration invalide doit arrêter les deux processus de la même façon.
 */
async function bootstrap(): Promise<void> {
  const env = loadEnv();

  const contexte = await NestFactory.createApplicationContext(WorkerModule);
  await contexte.init();

  console.log(`[worker] contexte initialisé (${env.NODE_ENV})`);

  const arreter = async (): Promise<void> => {
    await contexte.close();
    process.exit(0);
  };

  process.on("SIGINT", () => void arreter());
  process.on("SIGTERM", () => void arreter());
}

bootstrap().catch((erreur: unknown) => {
  console.error(erreur instanceof Error ? erreur.message : erreur);
  process.exit(1);
});
