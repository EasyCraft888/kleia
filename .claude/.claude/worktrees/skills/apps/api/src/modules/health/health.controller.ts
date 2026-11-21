import { Controller, Get } from "@nestjs/common";

/**
 * Liveness pure (D-12) : le processus répond, rien de plus.
 *
 * Volontairement sans sonde Postgres ni Redis, et sans DTO dans `contracts` :
 * il n'y a aucune entrée à valider et aucun front consommateur. Ce n'est pas
 * un précédent pour les endpoints métier, où « zod à toutes les frontières »
 * s'applique pleinement. La readiness (dépendances réellement jointes) sera
 * une route distincte, décidée côté exploitation.
 */
@Controller("health")
export class HealthController {
  @Get()
  check(): { status: "ok" } {
    return { status: "ok" };
  }
}
