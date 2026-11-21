/**
 * QualiControl — Catalogue core de dataTypes (v1.0.0)
 *
 * Types de données transverses à toutes les verticales de certification :
 * chaque template les RÉFÉRENCE (`{ "use": "core.customer" }`) au lieu de les
 * redéfinir. Bénéfice : un mapping de connecteur (Pipedrive → core.customer)
 * est déclaré une fois au niveau workspace et sert toutes les certifications.
 *
 * Règles :
 * - Le catalogue est du code versionné (ce fichier). Toute évolution d'un type
 *   incrémente CORE_CATALOG_VERSION.
 * - La résolution des refs se fait AU SNAPSHOT (resolveTemplate) : le snapshot
 *   embarque les définitions résolues + la version du catalogue, et reste
 *   auto-suffisant. Un projet n'est jamais impacté par une évolution du
 *   catalogue postérieure à son snapshot.
 * - Les champs `externalRef` sont les points d'ancrage des futurs mappings
 *   de connecteurs (id de l'objet dans le système source).
 */

import type { z } from "zod";
import type { dataTypeSchema } from "./certification-template.schema";

type CoreDataTypeDef = Omit<z.infer<typeof dataTypeSchema>, "origin">;

export const CORE_CATALOG_VERSION = "1.0.0";

export const CORE_DATA_TYPES: Record<string, CoreDataTypeDef> = {
  "entity-identity": {
    key: "entity-identity",
    label: "Identité de l'entité",
    description:
      "Identification légale de l'entité (SIRET). Tout changement remet en question les supports qui la mentionnent.",
    scope: "entity",
    cardinality: "single",
    fields: [
      { key: "siren", label: "SIREN", type: "string", required: true },
      { key: "siret", label: "SIRET", type: "string", required: true },
      { key: "legalName", label: "Raison sociale", type: "string", required: true },
      { key: "brandName", label: "Nom commercial", type: "string", required: false },
    ],
    sources: ["form", "api"],
  },

  customer: {
    key: "customer",
    label: "Client",
    description: "Client final (personne ou organisation) de l'entité.",
    scope: "entity",
    cardinality: "many",
    fields: [
      { key: "fullName", label: "Nom complet / raison sociale", type: "string", required: true },
      { key: "email", label: "Email", type: "string", required: false },
      { key: "phone", label: "Téléphone", type: "string", required: false },
      { key: "company", label: "Organisation", type: "string", required: false },
      { key: "externalRef", label: "Réf. système source", type: "string", required: false },
    ],
    sources: ["form", "connector"],
  },

  product: {
    key: "product",
    label: "Produit / prestation au catalogue",
    description: "Offre vendable de l'entité (formation, bilan, accompagnement...).",
    scope: "entity",
    cardinality: "many",
    fields: [
      { key: "name", label: "Nom", type: "string", required: true },
      { key: "description", label: "Description", type: "string", required: false },
      { key: "priceCents", label: "Prix (centimes)", type: "number", required: false },
      { key: "externalRef", label: "Réf. système source", type: "string", required: false },
    ],
    sources: ["form", "connector"],
  },

  sale: {
    key: "sale",
    label: "Vente",
    description: "Vente d'un produit à un client.",
    scope: "entity",
    cardinality: "many",
    fields: [
      { key: "customerRef", label: "Réf. client (core.customer)", type: "string", required: false },
      { key: "productRef", label: "Réf. produit (core.product)", type: "string", required: false },
      { key: "amountCents", label: "Montant (centimes)", type: "number", required: true },
      { key: "soldAt", label: "Date de vente", type: "date", required: true },
      { key: "externalRef", label: "Réf. système source", type: "string", required: false },
    ],
    sources: ["form", "connector"],
  },

  delivery: {
    key: "delivery",
    label: "Prestation réalisée",
    description:
      "Exécution d'une prestation (session livrée). Ancre les fenêtres temporelles (firstDelivery, perDelivery).",
    scope: "project",
    cardinality: "many",
    fields: [
      { key: "label", label: "Intitulé", type: "string", required: true },
      { key: "deliveredAt", label: "Date de réalisation", type: "date", required: true },
      { key: "productRef", label: "Réf. produit (core.product)", type: "string", required: false },
      { key: "externalRef", label: "Réf. système source", type: "string", required: false },
    ],
    sources: ["form", "connector"],
  },
};

export interface CoreCatalog {
  version: string;
  types: Record<string, CoreDataTypeDef>;
}

export const coreCatalog: CoreCatalog = {
  version: CORE_CATALOG_VERSION,
  types: CORE_DATA_TYPES,
};
