import type { INestApplication } from "@nestjs/common";
import { Test } from "@nestjs/testing";
import request from "supertest";
import { afterAll, beforeAll, describe, expect, it } from "vitest";

import { AppModule } from "../../app.module.js";

/**
 * Témoin mécanique de « `pnpm dev` démarre » (D-12). Liveness pure : l'endpoint
 * ne sonde ni Postgres ni Redis — la readiness est une décision d'exploitation
 * distincte. Ce test est le plus extérieur encore branchable (D-10) : le tuyau
 * HTTP est justement ce que la tranche livre.
 */
describe("GET /health", () => {
  let app: INestApplication;

  beforeAll(async () => {
    const moduleRef = await Test.createTestingModule({ imports: [AppModule] }).compile();

    app = moduleRef.createNestApplication();
    await app.init();
  });

  afterAll(async () => {
    await app.close();
  });

  it("répond 200 avec un corps constant", async () => {
    const reponse = await request(app.getHttpServer()).get("/health");

    expect(reponse.status).toBe(200);
    expect(reponse.body).toEqual({ status: "ok" });
  });
});
