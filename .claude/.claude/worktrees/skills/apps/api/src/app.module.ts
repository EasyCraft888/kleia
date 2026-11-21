import { Module } from "@nestjs/common";

import { HealthController } from "./modules/health/health.controller.js";

/** Racine de l'API. Les modules métier arrivent avec leur tranche. */
@Module({
  controllers: [HealthController],
})
export class AppModule {}
