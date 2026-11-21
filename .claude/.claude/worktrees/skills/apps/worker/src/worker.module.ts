import { Module } from "@nestjs/common";

/**
 * Racine du worker. Le dispatcher, les handlers et les schedulers arrivent
 * avec leur tranche — T1-3 pour la boucle outbox, T1-4 pour la conversion.
 */
@Module({})
export class WorkerModule {}
