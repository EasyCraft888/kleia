import { NestFactory } from "@nestjs/core";
import { describe, expect, it } from "vitest";

import { WorkerModule } from "./worker.module.js";

/**
 * Le worker n'ouvre pas de port (D-12) : sans consommateur, un serveur HTTP
 * serait spéculatif. Son observable de démarrage est donc l'initialisation de
 * son contexte Nest standalone — c'est ce que ce test exerce.
 */
describe("WorkerModule", () => {
  it("initialise puis ferme un contexte applicatif standalone", async () => {
    const contexte = await NestFactory.createApplicationContext(WorkerModule, {
      logger: false,
    });

    expect(contexte).toBeDefined();

    await expect(contexte.close()).resolves.not.toThrow();
  });
});
