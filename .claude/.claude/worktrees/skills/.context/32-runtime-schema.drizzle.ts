/**
 * QualiControl — Schéma Drizzle des tables runtime (v0)
 *
 * Traduction directe des design docs (runtime §2-3, catalogue d'events).
 * Conventions :
 * - tenancy : workspace_id NOT NULL partout (garde applicative, RLS plus tard)
 * - soft delete : archived_at / removed_at / revoked_at — jamais de DELETE
 * - JSONB typés côté app via .$type<> (zod à l'écriture, pas de contrainte pg)
 * - la logique vit dans la couche applicative ; Postgres stocke et garantit
 *   l'atomicité state+event (même transaction), rien d'autre
 */

import { sql } from "drizzle-orm";
import {
  bigserial,
  boolean,
  index,
  integer,
  jsonb,
  pgEnum,
  pgTable,
  primaryKey,
  smallint,
  text,
  timestamp,
  uniqueIndex,
  uuid,
} from "drizzle-orm/pg-core";

/* -------------------------------------------------------------------------- */
/* Enums                                                                      */
/* -------------------------------------------------------------------------- */

export const projectPhase = pgEnum("project_phase", [
  "preparation",
  "maintenance",
]);

export const evidenceStatus = pgEnum("evidence_status", [
  "inactive",
  "expected",
  "analyzing",
  "pending_review",
  "conform",
  "anomaly",
  "stale",
  "obsolete",
  "not_applicable",
]);

export const requirementStatus = pgEnum("requirement_status", [
  "not_applicable",
  "pending",
  "at_risk",
  "satisfied",
]);

export const documentOwnerScope = pgEnum("document_owner_scope", [
  "workspace",
  "entity",
  "project",
]);

export const conversionStatus = pgEnum("conversion_status", [
  "pending",
  "completed",
  "failed",
]);

export const dataRecordScope = pgEnum("data_record_scope", [
  "entity",
  "project",
]);

export const reviewTaskKind = pgEnum("review_task_kind", [
  "confirm_document_type", // qualification à confiance basse
  "review_verdict",        // humanReview=always ou anomalie
  "conversion_failed",     // fait workspace
  "analysis_failed",       // après épuisement des retries
]);

export const reviewTaskStatus = pgEnum("review_task_status", [
  "open",
  "done",
  "dismissed",
]);

/* -------------------------------------------------------------------------- */
/* Types JSONB partagés                                                       */
/* -------------------------------------------------------------------------- */

export type Actor =
  | { kind: "user"; id: string }
  | { kind: "system" }
  | { kind: "worker"; handler: string };

/** Provenance d'un verdict — loguée dans l'event et le cache */
export interface VerdictProvenance {
  validatorKey: string;
  configHash: string;
  promptKey?: string;
  promptVersion?: string;
  model?: string;
  contentHashes: string[]; // versions de documents lues
  dataHash?: string;       // hash du contexte data_records injecté
  tokensIn?: number;
  tokensOut?: number;
  costMilliCents?: number;
}

/* -------------------------------------------------------------------------- */
/* Contexte Workspace                                                         */
/* -------------------------------------------------------------------------- */

export const workspaces = pgTable("workspaces", {
  id: uuid("id").primaryKey().defaultRandom(),
  name: text("name").notNull(),
  createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  archivedAt: timestamp("archived_at", { withTimezone: true }),
});

export const entities = pgTable(
  "entities",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    workspaceId: uuid("workspace_id").notNull().references(() => workspaces.id),
    /** Dénormalisé pour lookup ; la vérité vit dans data_records core.entity-identity */
    siret: text("siret").notNull(),
    label: text("label").notNull(),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    archivedAt: timestamp("archived_at", { withTimezone: true }),
  },
  (t) => [uniqueIndex("entities_ws_siret").on(t.workspaceId, t.siret)]
);

export const documents = pgTable(
  "documents",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    workspaceId: uuid("workspace_id").notNull().references(() => workspaces.id),
    ownerScope: documentOwnerScope("owner_scope").notNull(),
    entityId: uuid("entity_id").references(() => entities.id),
    projectId: uuid("project_id"), // FK posée après la déclaration des projets
    title: text("title").notNull(),
    currentVersionId: uuid("current_version_id"),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    archivedAt: timestamp("archived_at", { withTimezone: true }),
  },
  (t) => [index("documents_ws").on(t.workspaceId)]
);

export const documentVersions = pgTable(
  "document_versions",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    documentId: uuid("document_id").notNull().references(() => documents.id),
    workspaceId: uuid("workspace_id").notNull().references(() => workspaces.id),
    versionNumber: integer("version_number").notNull(),
    s3Key: text("s3_key").notNull(),
    mimeType: text("mime_type").notNull(),
    sizeBytes: integer("size_bytes").notNull(),
    /** SHA-256 du binaire — clé du cache de verdicts et de l'épinglage */
    contentHash: text("content_hash").notNull(),
    conversionStatus: conversionStatus("conversion_status").notNull().default("pending"),
    /** Markdown anydoc (nullable tant que non converti / échec) */
    markdown: text("markdown"),
    conversionMeta: jsonb("conversion_meta").$type<{
      converter: string;      // "anydoc"
      converterVersion: string;
      convertedAt: string;
      error?: string;
    }>(),
    createdBy: jsonb("created_by").$type<Actor>().notNull(),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("docver_doc_num").on(t.documentId, t.versionNumber),
    index("docver_hash").on(t.contentHash),
  ]
);

export const dataRecords = pgTable(
  "data_records",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    workspaceId: uuid("workspace_id").notNull().references(() => workspaces.id),
    scope: dataRecordScope("scope").notNull(),
    entityId: uuid("entity_id").references(() => entities.id),
    projectId: uuid("project_id"),
    dataTypeKey: text("data_type_key").notNull(),
    payload: jsonb("payload").$type<Record<string, unknown>>().notNull(),
    /** SHA-256 du payload canonique — épinglage des verdicts */
    dataHash: text("data_hash").notNull(),
    source: jsonb("source").$type<
      | { kind: "form"; actor: Actor }
      | { kind: "connector"; connectorId: string; externalRef?: string }
      | { kind: "api" }
    >().notNull(),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
    deletedAt: timestamp("deleted_at", { withTimezone: true }),
  },
  (t) => [
    index("datarec_entity_type").on(t.entityId, t.dataTypeKey),
    index("datarec_project_type").on(t.projectId, t.dataTypeKey),
  ]
);

/* -------------------------------------------------------------------------- */
/* Contexte Certification                                                     */
/* -------------------------------------------------------------------------- */

export const certificationProjects = pgTable(
  "certification_projects",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    workspaceId: uuid("workspace_id").notNull().references(() => workspaces.id),
    entityId: uuid("entity_id").notNull().references(() => entities.id),
    name: text("name").notNull(),
    templateKey: text("template_key").notNull(),      // "qualiopi"
    templateVersion: text("template_version").notNull(),
    /** Snapshot RÉSOLU, auto-suffisant (certificationTemplateSchema) */
    snapshot: jsonb("snapshot").$type<Record<string, unknown>>().notNull(),
    scoping: jsonb("scoping").$type<Record<string, unknown>>().notNull(),
    phase: projectPhase("phase").notNull().default("preparation"),
    /**
     * Projection de readiness (recompute) : compteurs — jamais éditée.
     * Ventilée, pas réduite à un pourcentage : `attested` sépare ce qu'un
     * humain a déclaré de ce que le système a vérifié, `byAnomalySeverity`
     * permet une décision graduée (« zéro écart bloquant ») sans coder la
     * moindre règle de référentiel — les clés viennent du snapshot.
     */
    readiness: jsonb("readiness").$type<{
      satisfied: number;
      atRisk: number;
      pending: number;
      notApplicable: number;
      /** Sous-ensemble de `satisfied` obtenu par attestation humaine */
      attested: number;
      /** Compteurs d'anomalies par clé de meta.nonConformitySeverities */
      byAnomalySeverity: Record<string, number>;
      computedAt: string;
    }>(),
    /** Budget LLM : plafond ; le cumul vit dans llm_usage */
    llmBudgetMilliCents: integer("llm_budget_milli_cents"),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
    archivedAt: timestamp("archived_at", { withTimezone: true }),
  },
  (t) => [index("projects_ws").on(t.workspaceId)]
);

export const evidenceItems = pgTable(
  "evidence_items",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    workspaceId: uuid("workspace_id").notNull().references(() => workspaces.id),
    projectId: uuid("project_id").notNull().references(() => certificationProjects.id),
    evidenceTypeKey: text("evidence_type_key").notNull(),
    /** Occurrence pour les récurrences (perDelivery, annual) ; 1 sinon */
    occurrence: integer("occurrence").notNull().default(1),
    status: evidenceStatus("status").notNull(),
    subStatus: text("sub_status"),
    /** Fenêtre temporelle résolue en dates à l'instanciation */
    activeFrom: timestamp("active_from", { withTimezone: true }),
    expiresAt: timestamp("expires_at", { withTimezone: true }),
    staleSince: timestamp("stale_since", { withTimezone: true }),
    lastAnalyzedAt: timestamp("last_analyzed_at", { withTimezone: true }),
    lastVerdict: jsonb("last_verdict").$type<{
      outcome: "conform" | "anomaly" | "error";
      confidence?: number;
      findings: Array<{ severity: string; message: string }>;
      provenance: VerdictProvenance;
    }>(),
    /**
     * Gradation de l'écart quand status=anomaly : clé de
     * `meta.nonConformitySeverities` du snapshot. NULL si le référentiel ne
     * gradue pas (toute anomalie est alors bloquante). Aucune valeur de cette
     * colonne n'est connue du runtime.
     */
    anomalySeverity: text("anomaly_severity"),
    /**
     * Présente ⇒ l'élément de preuve a été satisfait par ATTESTATION HUMAINE
     * (`evidence.attested`), sans validateur ni LLM. C'est ce qui permet à la
     * readiness de compter séparément « attestée » et « vérifiée » — sans
     * cette distinction, l'utilisateur coche sa checklist en vert seul.
     */
    attestation: jsonb("attestation").$type<{
      by: string;   // user id
      at: string;   // ISO
      note?: string;
    }>(),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("evidence_project_type_occ").on(t.projectId, t.evidenceTypeKey, t.occurrence),
    index("evidence_status").on(t.projectId, t.status),
  ]
);

export const requirementStates = pgTable(
  "requirement_states",
  {
    projectId: uuid("project_id").notNull().references(() => certificationProjects.id),
    workspaceId: uuid("workspace_id").notNull().references(() => workspaces.id),
    requirementKey: text("requirement_key").notNull(),
    status: requirementStatus("status").notNull(),
    /** Détail du calcul (quels éléments manquent / posent problème) */
    detail: jsonb("detail").$type<Record<string, unknown>>(),
    computedAt: timestamp("computed_at", { withTimezone: true }).notNull(),
  },
  (t) => [primaryKey({ columns: [t.projectId, t.requirementKey] })]
);

/* ---- Périmètre du projet (le data lake vu du projet) ---- */

export const projectDocumentAttachments = pgTable(
  "project_document_attachments",
  {
    projectId: uuid("project_id").notNull().references(() => certificationProjects.id),
    documentId: uuid("document_id").notNull().references(() => documents.id),
    workspaceId: uuid("workspace_id").notNull().references(() => workspaces.id),
    attachedBy: jsonb("attached_by").$type<Actor>().notNull(),
    attachedAt: timestamp("attached_at", { withTimezone: true }).notNull().defaultNow(),
    detachedAt: timestamp("detached_at", { withTimezone: true }),
  },
  (t) => [primaryKey({ columns: [t.projectId, t.documentId] })]
);

export const projectDataGrants = pgTable(
  "project_data_grants",
  {
    projectId: uuid("project_id").notNull().references(() => certificationProjects.id),
    workspaceId: uuid("workspace_id").notNull().references(() => workspaces.id),
    dataTypeKey: text("data_type_key").notNull(),
    grantedAt: timestamp("granted_at", { withTimezone: true }).notNull().defaultNow(),
    revokedAt: timestamp("revoked_at", { withTimezone: true }),
  },
  (t) => [primaryKey({ columns: [t.projectId, t.dataTypeKey] })]
);

/* ---- Liens élément de preuve ↔ versions de documents (épinglage) ---- */

export const evidenceDocumentLinks = pgTable(
  "evidence_document_links",
  {
    evidenceItemId: uuid("evidence_item_id").notNull().references(() => evidenceItems.id),
    documentVersionId: uuid("document_version_id").notNull().references(() => documentVersions.id),
    workspaceId: uuid("workspace_id").notNull().references(() => workspaces.id),
    linkedBy: jsonb("linked_by").$type<Actor>().notNull(),
    /** Confiance de la qualification si lien automatique */
    qualificationConfidence: integer("qualification_confidence"), // 0-100
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    removedAt: timestamp("removed_at", { withTimezone: true }),
  },
  (t) => [primaryKey({ columns: [t.evidenceItemId, t.documentVersionId] })]
);

/* ---- Revue humaine ---- */

export const reviewTasks = pgTable(
  "review_tasks",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    workspaceId: uuid("workspace_id").notNull().references(() => workspaces.id),
    /** NULL = tâche workspace (ex. conversion_failed) */
    projectId: uuid("project_id").references(() => certificationProjects.id),
    kind: reviewTaskKind("kind").notNull(),
    /** Réfs vers le sujet : evidenceItemId, documentVersionId, ... */
    subject: jsonb("subject").$type<Record<string, string>>().notNull(),
    status: reviewTaskStatus("status").notNull().default("open"),
    decision: jsonb("decision").$type<Record<string, unknown>>(),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    resolvedAt: timestamp("resolved_at", { withTimezone: true }),
    resolvedBy: jsonb("resolved_by").$type<Actor>(),
  },
  (t) => [index("review_open").on(t.workspaceId, t.status)]
);

/* -------------------------------------------------------------------------- */
/* Event log + outbox (une seule table, cf. design runtime §3)                */
/* -------------------------------------------------------------------------- */

export const events = pgTable(
  "events",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    seq: bigserial("seq", { mode: "bigint" }).notNull().unique(),
    type: text("type").notNull(),
    schemaVersion: smallint("schema_version").notNull().default(1),
    occurredAt: timestamp("occurred_at", { withTimezone: true }).notNull().defaultNow(),
    workspaceId: uuid("workspace_id").notNull(),
    /** NULL = event du stream workspace ; sinon stream project */
    projectId: uuid("project_id"),
    actor: jsonb("actor").$type<Actor>().notNull(),
    correlationId: uuid("correlation_id").notNull(),
    causationId: uuid("causation_id"),
    payload: jsonb("payload").$type<Record<string, unknown>>().notNull(),
    dispatchedAt: timestamp("dispatched_at", { withTimezone: true }),
  },
  (t) => [
    // Outbox : le dispatcher ne balaye que les non-dispatchés
    index("events_undispatched")
      .on(t.seq)
      .where(sql`${t.dispatchedAt} IS NULL`),
    index("events_project_seq").on(t.projectId, t.seq),
    index("events_ws_seq").on(t.workspaceId, t.seq),
    index("events_correlation").on(t.correlationId),
  ]
);

/* -------------------------------------------------------------------------- */
/* Cache de verdicts & consommation LLM                                       */
/* -------------------------------------------------------------------------- */

export const verdictCache = pgTable(
  "verdict_cache",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    workspaceId: uuid("workspace_id").notNull(),
    /** Clé composite : mêmes entrées ⇒ même verdict, rejoué sans LLM */
    contentHash: text("content_hash").notNull(),   // hash agrégé des documents
    dataHash: text("data_hash").notNull(),         // hash du contexte data ("" si aucun)
    validatorKey: text("validator_key").notNull(),
    configHash: text("config_hash").notNull(),
    promptVersion: text("prompt_version").notNull(), // "" si non-LLM
    model: text("model").notNull(),                  // "" si non-LLM
    verdict: jsonb("verdict").$type<Record<string, unknown>>().notNull(),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("verdict_cache_key").on(
      t.contentHash, t.dataHash, t.validatorKey, t.configHash, t.promptVersion, t.model
    ),
  ]
);

export const llmUsage = pgTable(
  "llm_usage",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    workspaceId: uuid("workspace_id").notNull(),
    projectId: uuid("project_id").notNull(),
    /** Période AAAA-MM — une ligne par projet et par mois, upsert incrémental */
    period: text("period").notNull(),
    tokensIn: integer("tokens_in").notNull().default(0),
    tokensOut: integer("tokens_out").notNull().default(0),
    costMilliCents: integer("cost_milli_cents").notNull().default(0),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [uniqueIndex("llm_usage_project_period").on(t.projectId, t.period)]
);
