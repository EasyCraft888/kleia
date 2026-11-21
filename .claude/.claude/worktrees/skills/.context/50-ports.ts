/**
 * QualiControl — packages/ports (spec v0)
 *
 * TOUTES les frontières d'inversion de dépendance du système. Les use cases
 * (services NestJS) et le domaine ne dépendent que de ce fichier ; les
 * implémentations vivent dans packages/infra (drizzle, bullmq, s3, ai sdk,
 * anydoc) et sont bindées par token dans les modules NestJS.
 *
 * Convention : les tokens sont des CLASSES ABSTRAITES — à la fois type et
 * token d'injection NestJS, zéro string à maintenir.
 */

import type { z } from "zod";
import type {
  CertificationTemplate,
  EvidenceValidationVerdict,
} from "./certification-template.schema";

/* -------------------------------------------------------------------------- */
/* Types transverses                                                          */
/* -------------------------------------------------------------------------- */

export type Actor =
  | { kind: "user"; id: string }
  | { kind: "system" }
  | { kind: "worker"; handler: string };

export interface NewDomainEvent {
  type: string;
  schemaVersion?: number;
  workspaceId: string;
  projectId?: string;
  actor: Actor;
  /** Repris de l'event causal ; généré si début de chaîne */
  correlationId?: string;
  causationId?: string;
  payload: Record<string, unknown>;
}

export interface StoredEvent extends Required<Omit<NewDomainEvent, "projectId" | "causationId">> {
  id: string;
  seq: bigint;
  projectId?: string;
  causationId?: string;
  occurredAt: Date;
}

/* -------------------------------------------------------------------------- */
/* Horloge (le temps est une dépendance comme une autre)                      */
/* -------------------------------------------------------------------------- */

export abstract class Clock {
  abstract now(): Date;
}

/* -------------------------------------------------------------------------- */
/* Unit of Work — l'invariant transactionnel state + event                    */
/* -------------------------------------------------------------------------- */
/**
 * Un use case qui modifie l'état passe par `run()`. Les repositories du
 * TxContext sont liés à la transaction ; `events.append` écrit dans la même
 * transaction (outbox). Le commit rend les deux visibles atomiquement — ou
 * aucun des deux.
 */

export abstract class UnitOfWork {
  abstract run<T>(fn: (tx: TxContext) => Promise<T>): Promise<T>;
}

export interface TxContext {
  projects: ProjectRepository;
  evidenceItems: EvidenceItemRepository;
  documents: DocumentRepository;
  dataRecords: DataRecordRepository;
  attachments: AttachmentRepository;
  grants: DataGrantRepository;
  reviews: ReviewTaskRepository;
  requirements: RequirementStateRepository;
  events: EventAppender;
}

export interface EventAppender {
  append(event: NewDomainEvent): void; // bufferisé, flush au commit
}

/* -------------------------------------------------------------------------- */
/* Repositories (interfaces minimales — étendues au fil des use cases)        */
/* -------------------------------------------------------------------------- */
/**
 * Règles :
 * - un repository parle en entités du domaine ou en records simples, jamais
 *   en types Drizzle ;
 * - toute méthode de lecture destinée à un use case tenant-scopé prend le
 *   workspaceId (la garde applicative de tenancy vit ICI, une fois) ;
 * - pas de méthode générique `query()` : chaque besoin nommé explicitement.
 */

export interface ProjectRepository {
  getById(id: string): Promise<CertificationProjectRecord>;
  listByWorkspace(workspaceId: string): Promise<CertificationProjectRecord[]>;
  create(p: Omit<CertificationProjectRecord, "id" | "createdAt">): Promise<CertificationProjectRecord>;
  updateScoping(id: string, scoping: Record<string, unknown>): Promise<void>;
  updateReadiness(id: string, readiness: Record<string, unknown>): Promise<void>;
}

export interface CertificationProjectRecord {
  id: string;
  workspaceId: string;
  entityId: string;
  name: string;
  templateKey: string;
  templateVersion: string;
  snapshot: CertificationTemplate;
  scoping: Record<string, unknown>;
  phase: "preparation" | "maintenance";
  createdAt: Date;
}

export type EvidenceStatus =
  | "inactive" | "expected" | "analyzing" | "pending_review"
  | "conform" | "anomaly" | "stale" | "obsolete" | "not_applicable";

export interface EvidenceItemRecord {
  id: string;
  projectId: string;
  workspaceId: string;
  evidenceTypeKey: string;
  occurrence: number;
  status: EvidenceStatus;
  subStatus?: string;
  activeFrom?: Date;
  expiresAt?: Date;
  lastVerdict?: EvidenceValidationVerdict & { provenance?: Record<string, unknown> };
  /** Gradation de l'écart si status=anomaly : clé de meta.nonConformitySeverities */
  anomalySeverity?: string;
  /** Présente ⇒ satisfaite par attestation humaine (aucun validateur, aucun LLM) */
  attestation?: { by: string; at: Date; note?: string };
}

export interface EvidenceItemRepository {
  getById(id: string): Promise<EvidenceItemRecord>;
  getForUpdate(id: string): Promise<EvidenceItemRecord>; // SELECT ... FOR UPDATE
  listByProject(projectId: string): Promise<EvidenceItemRecord[]>;
  listLinkedToDocumentVersion(documentVersionId: string): Promise<EvidenceItemRecord[]>;
  create(p: Omit<EvidenceItemRecord, "id">): Promise<EvidenceItemRecord>;
  setStatus(id: string, status: EvidenceStatus, patch?: Partial<EvidenceItemRecord>): Promise<void>;
}

export interface DocumentRepository {
  getById(id: string): Promise<DocumentRecord>;
  getVersion(versionId: string): Promise<DocumentVersionRecord>;
  createVersion(v: Omit<DocumentVersionRecord, "id" | "versionNumber">): Promise<DocumentVersionRecord>;
  setVersionMarkdown(versionId: string, markdown: string, meta: Record<string, unknown>): Promise<void>;
}

export interface DocumentRecord {
  id: string;
  workspaceId: string;
  ownerScope: "workspace" | "entity" | "project";
  entityId?: string;
  projectId?: string;
  title: string;
  currentVersionId?: string;
}

export interface DocumentVersionRecord {
  id: string;
  documentId: string;
  workspaceId: string;
  versionNumber: number;
  s3Key: string;
  mimeType: string;
  contentHash: string;
  conversionStatus: "pending" | "completed" | "failed";
  markdown?: string;
}

export interface DataRecordRepository {
  listByType(scope: { entityId?: string; projectId?: string }, dataTypeKey: string): Promise<DataRecordRow[]>;
  upsert(r: Omit<DataRecordRow, "id" | "dataHash">): Promise<{ row: DataRecordRow; changedFields: string[] }>;
}

export interface DataRecordRow {
  id: string;
  workspaceId: string;
  scope: "entity" | "project";
  entityId?: string;
  projectId?: string;
  dataTypeKey: string;
  payload: Record<string, unknown>;
  dataHash: string;
}

export interface AttachmentRepository {
  create(a: { projectId: string; documentId: string; workspaceId: string; attachedBy: Actor; attachedAt: Date }): Promise<void>;
  isAttached(projectId: string, documentId: string): Promise<boolean>;
  listProjectsWithDocument(documentId: string): Promise<string[]>; // fan-out P4
}

export interface DataGrantRepository {
  grant(projectId: string, workspaceId: string, dataTypeKeys: string[]): Promise<void>;
  isGranted(projectId: string, dataTypeKey: string): Promise<boolean>;
  listProjectsWithGrant(workspaceId: string, dataTypeKey: string): Promise<string[]>; // fan-out P4
}

export interface ReviewTaskRepository {
  open(t: { workspaceId: string; projectId?: string; kind: string; subject: Record<string, string> }): Promise<void>;
  resolve(id: string, decision: Record<string, unknown>, by: Actor): Promise<void>;
}

export interface RequirementStateRepository {
  upsertMany(projectId: string, states: Array<{ requirementKey: string; status: string; detail?: unknown; computedAt: Date }>): Promise<void>;
}

/* -------------------------------------------------------------------------- */
/* Event store (côté dispatcher, HORS transaction use case)                   */
/* -------------------------------------------------------------------------- */

export abstract class EventStore {
  abstract fetchUndispatched(limit: number): Promise<StoredEvent[]>; // SKIP LOCKED
  abstract markDispatched(ids: string[]): Promise<void>;
  abstract listByCorrelation(correlationId: string): Promise<StoredEvent[]>; // audit trail
}

/** Carte de souscriptions : donnée déclarative du worker, pas un port infra */
export type SubscriptionMap = Record<string /* event type */, string[] /* handler names */>;

/* -------------------------------------------------------------------------- */
/* Jobs (l'abstraction au-dessus de BullMQ)                                   */
/* -------------------------------------------------------------------------- */
/**
 * `jobId` porte l'idempotence (dédup) ET la coalescence : deux enqueue avec
 * le même jobId pendant le delay = un seul job. Sémantique exigée de toute
 * implémentation ; c'est le contrat, pas un détail BullMQ.
 */

export type QueueName = "convert" | "analyze" | "recompute" | "housekeeping";

export interface JobSpec {
  queue: QueueName;
  name: string;              // nom du handler
  jobId: string;             // ex: "analyze:<evidenceItemId>" ou "<handler>:<eventId>"
  payload: Record<string, unknown>;
  delayMs?: number;          // coalescence (60 s pour analyze)
}

export abstract class JobQueue {
  abstract enqueue(job: JobSpec): Promise<void>;
  abstract scheduleRepeating(job: Omit<JobSpec, "jobId" | "delayMs">, cronExpr: string): Promise<void>;
}

export interface JobContext {
  attempt: number;
  enqueue(job: JobSpec): Promise<void>; // chaînage
}

/** Implémenté par chaque handler du worker ; le runtime (infra/bullmq) les monte */
export interface JobHandler {
  queue: QueueName;
  name: string;
  handle(payload: Record<string, unknown>, ctx: JobContext): Promise<void>;
}

/** Politique par queue — config déclarative consommée par infra/bullmq */
export interface QueuePolicy {
  concurrency: number;
  attempts: number;
  backoffMs: { min: number; max: number };
  /** ratio d'appels/minute max (rate limit provider LLM pour "analyze") */
  ratePerMinute?: number;
}

/* -------------------------------------------------------------------------- */
/* LLM (l'abstraction "LLM agnostic")                                         */
/* -------------------------------------------------------------------------- */
/**
 * Un seul besoin dans tout le système : une génération STRUCTURÉE validée
 * par un schéma zod, à température 0. Pas de streaming, pas d'outils, pas
 * de chat. Cette étroitesse est voulue : le port reste trivialement
 * réimplémentable (AI SDK aujourd'hui, autre chose demain).
 */

export abstract class LlmClient {
  abstract generateStructured<T>(req: {
    schema: z.ZodType<T>;
    system: string;
    user: string;
    model?: string;          // défaut : config env
    maxOutputTokens?: number;
  }): Promise<{
    value: T;
    usage: { tokensIn: number; tokensOut: number; costMilliCents?: number };
    model: string;           // modèle effectivement utilisé (provenance)
  }>;
}

/* -------------------------------------------------------------------------- */
/* Stockage objet & conversion documentaire                                   */
/* -------------------------------------------------------------------------- */

export abstract class ObjectStorage {
  abstract put(key: string, body: Uint8Array, contentType: string): Promise<void>;
  abstract get(key: string): Promise<Uint8Array>;
  abstract presignedUploadUrl(key: string, contentType: string, ttlSec: number): Promise<string>;
}

export abstract class DocumentConverter {
  /** markdown LLM-ready ; throw ConversionError (jamais de fallback dégradé silencieux) */
  abstract toMarkdown(input: {
    bytes: Uint8Array;
    mimeType: string;
    filename?: string;
  }): Promise<{ markdown: string; converter: string; converterVersion: string }>;
}

/* -------------------------------------------------------------------------- */
/* Budget LLM                                                                 */
/* -------------------------------------------------------------------------- */

export abstract class LlmBudget {
  /** Vérifie ET réserve ; false = plafond atteint (→ project.llm_budget.exceeded) */
  abstract tryConsume(projectId: string, estimatedMilliCents: number): Promise<boolean>;
  abstract record(projectId: string, usage: { tokensIn: number; tokensOut: number; costMilliCents: number }): Promise<void>;
}
