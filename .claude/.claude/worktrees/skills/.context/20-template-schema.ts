/**
 * QualiControl — Certification Template Schema (v0.4)
 *
 * Le template est l'API centrale du système :
 * - le questionnaire de scoping génère le formulaire de création de projet
 * - le moteur de règles (Condition) calcule l'applicabilité des exigences
 * - les evidenceTypes instancient la checklist d'éléments de preuve du projet
 * - les dataTypes déclarent les données typées ; les liens documents/données
 *   → éléments de preuve rendent l'invalidation dérivable automatiquement
 * - le schéma zod est LA barrière de validation : peu importe qui édite
 *   (humain, skill IA), un template invalide ne passe pas.
 *
 * Un projet snapshotte le template complet à sa création (templateKey + version
 * + contenu figé en JSONB). Les migrations inter-versions sont un outillage
 * séparé, hors scope de ce schéma.
 *
 * v0.4 : généralisation dictée par la 2e certification (ISO 14001).
 *  - evidenceType.kind += "attestation" : une exigence peut être satisfaite par
 *    une attestation humaine, sans contenu analysable et sans LLM (entretien,
 *    observation terrain, locaux) ou quand la conversion échoue. Comptée
 *    séparément dans la readiness : attestée ≠ vérifiée.
 *  - meta.nonConformitySeverities : échelle de gradation des écarts déclarée
 *    par le référentiel (majeure/mineure/observation), jamais dans le runtime.
 * NON retenu : nœud de comptage `{ atLeast, of }` dans SufficiencyExpr — seule
 * une certification à comptage de pièces le justifierait (cf. 01-decisions.md).
 *
 * v0.3 : catalogue core. Deux formats distincts :
 *  - AUTHORED (authoredTemplateSchema) : ce qu'on édite — les dataTypes
 *    peuvent être des refs `{ use: "core.customer" }` vers le catalogue core.
 *  - RESOLVED (certificationTemplateSchema) : le format du SNAPSHOT — toutes
 *    les refs sont résolues en définitions complètes (resolveTemplate), le
 *    snapshot est auto-suffisant. L'intégrité référentielle (superRefine)
 *    n'est vérifiée que sur le format résolu.
 *
 * v0.2 : ajout des dataTypes (données typées de première classe) et des
 * dataBindings sur les éléments de preuve. L'invalidation fine
 * document→élément et donnée→élément est désormais IMPLICITE (dérivée des acceptedDocumentTypes
 * et dataBindings) ; les invalidationRules explicites ne servent plus qu'aux
 * cas transverses (portées larges, cas "nucléaires"). La propagation
 * ascendante élément → exigence → groupe → certification est assurée par
 * le recompute du runtime (projection dérivée), rien à déclarer ici.
 */

import { z } from "zod";

/* -------------------------------------------------------------------------- */
/* 1. Moteur de règles — Condition                                            */
/* -------------------------------------------------------------------------- */
/**
 * Langage de conditions JSON, évaluable côté serveur ET côté client
 * (pour la visibilité dynamique des questions du formulaire de scoping).
 *
 * Namespaces des variables :
 *   scoping.<questionKey>            — réponses au questionnaire de scoping
 *   project.<field>                  — champs du projet (phase, dates, ...)
 *   data.<dataTypeKey>.<fieldKey>    — données typées (déclarées dans dataTypes)
 */

export const comparisonOpSchema = z.enum([
  "eq", "neq",          // égalité
  "in", "notIn",        // valeur ∈ liste (value: array)
  "includes",           // la variable (array) contient value
  "intersects",         // la variable (array) intersecte value (array)
  "gte", "gt", "lte", "lt",
  "isSet", "isNotSet",
]);

export type Condition =
  | { all: Condition[] }
  | { any: Condition[] }
  | { not: Condition }
  | { var: string; op: z.infer<typeof comparisonOpSchema>; value?: unknown };

export const conditionSchema: z.ZodType<Condition> = z.lazy(() =>
  z.union([
    z.object({ all: z.array(conditionSchema).min(1) }).strict(),
    z.object({ any: z.array(conditionSchema).min(1) }).strict(),
    z.object({ not: conditionSchema }).strict(),
    z
      .object({
        var: z.string().regex(/^(scoping|project|data)\.[a-zA-Z0-9_.-]+$/),
        op: comparisonOpSchema,
        value: z.unknown().optional(),
      })
      .strict(),
  ])
);

/** `true` littéral = toujours applicable (lisibilité des templates) */
export const applicabilitySchema = z.union([z.literal(true), conditionSchema]);

/* -------------------------------------------------------------------------- */
/* 2. Questionnaire de scoping                                                */
/* -------------------------------------------------------------------------- */
/**
 * Rempli à la création du projet (modifiable ensuite → event
 * `project.scoping.updated` → re-calcul de l'applicabilité → diff de la
 * checklist d'éléments de preuve).
 */

const scopingQuestionBase = {
  key: z.string().regex(/^[a-z][a-zA-Z0-9_]*$/),
  label: z.string().min(1),
  help: z.string().optional(),
  required: z.boolean().default(true),
  /** Visibilité conditionnelle dans le formulaire généré */
  visibleIf: conditionSchema.optional(),
};

export const scopingQuestionSchema = z.discriminatedUnion("type", [
  z.object({ ...scopingQuestionBase, type: z.literal("boolean") }).strict(),
  z
    .object({
      ...scopingQuestionBase,
      type: z.literal("single_choice"),
      options: z
        .array(z.object({ value: z.string(), label: z.string() }).strict())
        .min(2),
    })
    .strict(),
  z
    .object({
      ...scopingQuestionBase,
      type: z.literal("multi_choice"),
      options: z
        .array(z.object({ value: z.string(), label: z.string() }).strict())
        .min(1),
    })
    .strict(),
  z
    .object({
      ...scopingQuestionBase,
      type: z.literal("number"),
      min: z.number().optional(),
      max: z.number().optional(),
    })
    .strict(),
  z.object({ ...scopingQuestionBase, type: z.literal("text") }).strict(),
  z.object({ ...scopingQuestionBase, type: z.literal("date") }).strict(),
]);

/* -------------------------------------------------------------------------- */
/* 3. Types de données (dataTypes)                                            */
/* -------------------------------------------------------------------------- */
/**
 * Données typées de première classe. Au runtime, chaque dataType donne des
 * `data_records` (JSONB validé contre `fields`), alimentés par formulaire,
 * connecteur ou API. Tout changement émet `data.record.changed`, et le
 * résolveur d'invalidation retrouve les éléments concernés via les
 * dataBindings — aucune règle manuelle nécessaire pour le cas nominal.
 */

export const dataFieldSchema = z
  .object({
    key: z.string().regex(/^[a-z][a-zA-Z0-9_]*$/),
    label: z.string(),
    type: z.enum(["string", "number", "boolean", "date", "enum", "string[]"]),
    required: z.boolean().default(true),
    /** Obligatoire si type = enum */
    enumValues: z.array(z.string()).optional(),
  })
  .strict()
  .refine((f) => f.type !== "enum" || (f.enumValues?.length ?? 0) > 0, {
    message: "enumValues requis pour type=enum",
  });

export const dataTypeSchema = z
  .object({
    key: z.string().regex(/^[a-z][a-z0-9-]*$/),
    label: z.string(),
    description: z.string().optional(),
    /** Où vit l'enregistrement : partagé par l'entité ou propre au projet */
    scope: z.enum(["entity", "project"]),
    /** single = un enregistrement (identité) ; many = collection (prestations) */
    cardinality: z.enum(["single", "many"]),
    fields: z.array(dataFieldSchema).min(1),
    /** Provenances autorisées (informatif pour l'UI et les connecteurs) */
    sources: z.array(z.enum(["form", "connector", "api"])).default(["form"]),
    /** Présent si le type est issu du catalogue core (posé à la résolution) */
    origin: z
      .object({ catalog: z.string(), key: z.string(), version: z.string() })
      .strict()
      .optional(),
  })
  .strict();

/**
 * Réf vers le catalogue core (format authored uniquement).
 * `extraFields` étend le type core avec des champs propres au template
 * (ex. Qualiopi ajoute `category` af/bc/vae/cfa sur core.delivery).
 */
export const dataTypeUseSchema = z
  .object({
    use: z.string().regex(/^core\.[a-z][a-z0-9-]*$/),
    label: z.string().optional(),
    description: z.string().optional(),
    sources: z.array(z.enum(["form", "connector", "api"])).optional(),
    extraFields: z.array(dataFieldSchema).default([]),
  })
  .strict();

/* -------------------------------------------------------------------------- */
/* 4. Types de documents & types d'éléments de preuve                        */
/* -------------------------------------------------------------------------- */

export const documentTypeSchema = z
  .object({
    key: z.string().regex(/^[a-z][a-z0-9-]*$/),
    label: z.string(),
    description: z.string().optional(),
    /**
     * Indice pour l'étape "Document Qualification" (le LLM classe un upload
     * dans un documentType) : signaux textuels attendus.
     */
    qualificationHints: z.array(z.string()).default([]),
  })
  .strict();

/**
 * Référence à un validateur du registry code (pas d'eval dynamique).
 * `key` doit exister dans le ValidatorRegistry du repo ; `config` est
 * validé par le zod schema déclaré par le validateur lui-même au boot.
 */
export const validatorRefSchema = z
  .object({
    key: z.string(), // ex: "llm.evidence-analysis", "zod.structured-check", "custom.siret-match"
    config: z.record(z.string(), z.unknown()).default({}),
  })
  .strict();

/**
 * Liaison élément de preuve ↔ dataType. Deux rôles :
 *  - subject : les enregistrements SONT le contenu validé (kind=data)
 *  - context : les enregistrements sont injectés dans le contexte de
 *              validation (LLM ou custom) ; tout changement invalide l'élément
 * Dans les deux cas, le lien nourrit le graphe d'invalidation dérivé.
 */
export const dataBindingSchema = z
  .object({
    dataType: z.string(),
    role: z.enum(["subject", "context"]),
  })
  .strict();

/**
 * Fenêtre temporelle d'un élément de preuve. Un élément inactif n'est pas
 * exigé ;
 * quand elle devient active (event `evidence.activated`, émis par le scheduler
 * quotidien qui ré-évalue les fenêtres), elle passe en `expected` et
 * peut déclencher une alerte.
 */
export const temporalRuleSchema = z
  .object({
    /** Ancre de départ d'exigibilité */
    activeFrom: z.enum([
      "projectCreation",
      "firstDelivery",     // 1re prestation réalisée (donnée projet)
      "certificationDate", // début du cycle (phase maintien)
    ]),
    /** Décalage en jours par rapport à l'ancre (peut être négatif) */
    offsetDays: z.number().int().default(0),
    /** Récurrence : l'élément de preuve doit être renouvelé */
    recurrence: z.enum(["none", "perDelivery", "annual"]).default("none"),
    /** Durée de validité en jours ; expirée → statut `obsolete` */
    validityDays: z.number().int().positive().optional(),
  })
  .strict();

export const evidenceTypeSchema = z
  .object({
    key: z.string().regex(/^[a-z][a-z0-9-]*$/),
    label: z.string(),
    description: z.string(),
    /**
     * Nature de ce qui satisfait l'exigence :
     *  - document    : une ou plusieurs pièces converties en markdown
     *  - data        : des enregistrements typés (dataBindings role=subject)
     *  - url         : une ressource en ligne
     *  - attestation : AUCUN contenu analysable — un humain atteste. Couvre
     *                  les exigences qui ne seront jamais servies par un document
     *                  (entretien, observation terrain, mise en situation,
     *                  locaux) et sert de porte de sortie quand la conversion
     *                  échoue. Une attestation n'est JAMAIS un élément
     *                  vérifié : la readiness la compte séparément.
     */
    kind: z.enum(["document", "data", "url", "attestation"]),
    /** Pour kind=document : documentTypes acceptés (refs) */
    acceptedDocumentTypes: z.array(z.string()).default([]),
    /** Liaisons données typées (subject pour kind=data, context sinon) */
    dataBindings: z.array(dataBindingSchema).default([]),
    /**
     * Pipeline de validation, exécuté dans l'ordre. Obligatoire sauf pour
     * kind=attestation, qui ne passe par aucun validateur (donc aucun LLM).
     */
    validators: z.array(validatorRefSchema).default([]),
    /**
     * Politique human-in-the-loop :
     *  - always    : tout verdict passe par un humain
     *  - onAnomaly : verdict "conforme" auto-accepté, anomalie → revue humaine
     * (pas de "never" : un verdict négatif n'est jamais silencieusement final)
     */
    humanReview: z.enum(["always", "onAnomaly"]).default("onAnomaly"),
    temporal: temporalRuleSchema.optional(),
    /** Sous-statuts spécifiques à ce type (en plus des statuts communs) */
    subStatuses: z.array(z.string()).default([]),
  })
  .strict()
  .superRefine((p, ctx) => {
    if (p.kind === "document" && p.acceptedDocumentTypes.length === 0)
      ctx.addIssue({
        code: "custom",
        message: "kind=document exige au moins un acceptedDocumentType",
      });
    if (
      p.kind === "data" &&
      !p.dataBindings.some((b) => b.role === "subject")
    )
      ctx.addIssue({
        code: "custom",
        message: "kind=data exige au moins un dataBinding role=subject",
      });
    if (p.kind === "attestation") {
      if (p.validators.length > 0)
        ctx.addIssue({
          code: "custom",
          message:
            "kind=attestation n'a pas de validateur (aucun contenu à analyser)",
        });
      if (p.humanReview !== "always")
        ctx.addIssue({
          code: "custom",
          message: "kind=attestation impose humanReview=always",
        });
    } else if (p.validators.length === 0)
      ctx.addIssue({
        code: "custom",
        message: `kind=${p.kind} exige au moins un validateur`,
      });
  });

/* -------------------------------------------------------------------------- */
/* 5. Groupes d'exigences & exigences                                         */
/* -------------------------------------------------------------------------- */

/** Suffisance : quels éléments de preuve satisfont l'exigence (ET/OU) */
export type SufficiencyExpr =
  | { all: SufficiencyExpr[] }
  | { any: SufficiencyExpr[] }
  | { evidence: string }; // ref evidenceType.key

export const sufficiencySchema: z.ZodType<SufficiencyExpr> = z.lazy(() =>
  z.union([
    z.object({ all: z.array(sufficiencySchema).min(1) }).strict(),
    z.object({ any: z.array(sufficiencySchema).min(1) }).strict(),
    z.object({ evidence: z.string() }).strict(),
  ])
);

export const requirementSchema = z
  .object({
    key: z.string().regex(/^[a-z0-9-]+$/), // ex: "ind-01"
    ref: z.string(),                        // ex: "Indicateur 1"
    label: z.string(),
    /** Texte officiel de l'exigence (source : référentiel) */
    text: z.string(),
    /** Notes du guide de lecture / conseils d'audit (affiché au client) */
    auditNotes: z.string().optional(),
    /** Description de la non-conformité (mineure/majeure) */
    nonConformityNotes: z.string().optional(),
    applicability: applicabilitySchema,
    /**
     * Variantes par contexte : un nouvel entrant est audité sur des éléments
     * d'engagement/process ; en surveillance/renouvellement, sur des éléments
     * d'exécution. Chaque variante a sa propre suffisance.
     * `default` est obligatoire ; le premier override dont la condition
     * matche l'emporte.
     */
    sufficiency: z
      .object({
        default: sufficiencySchema,
        overrides: z
          .array(
            z
              .object({ when: conditionSchema, expr: sufficiencySchema })
              .strict()
          )
          .default([]),
      })
      .strict(),
  })
  .strict();

export const requirementGroupSchema = z
  .object({
    key: z.string().regex(/^[a-z0-9-]+$/), // ex: "crit-1"
    ref: z.string(),                        // ex: "Critère 1"
    label: z.string(),
    requirements: z.array(requirementSchema).min(1),
  })
  .strict();

/* -------------------------------------------------------------------------- */
/* 6. Invalidation explicite (cas transverses uniquement)                     */
/* -------------------------------------------------------------------------- */
/**
 * L'invalidation NOMINALE est dérivée, sans déclaration :
 *  - document remplacé  → éléments liés (evidence_document_links au runtime,
 *    candidates via acceptedDocumentTypes)
 *  - data record modifié → éléments dont dataBindings référence le dataType
 *  - élément invalidé   → recompute exigence → groupe → certification
 *    (projection ascendante du runtime, automatique)
 *
 * Les règles ci-dessous couvrent le reste : portées larges déclenchées par
 * un champ précis (ex. raison sociale → tout), et effets de bord du scoping.
 */

export const invalidationRuleSchema = z
  .object({
    key: z.string(),
    description: z.string(),
    /** Déclencheur */
    on: z.discriminatedUnion("source", [
      // Un champ d'un dataType change (field omis = tout le dataType)
      z
        .object({
          source: z.literal("data"),
          dataType: z.string(),
          field: z.string().optional(),
        })
        .strict(),
      // Une réponse de scoping change
      z
        .object({ source: z.literal("scoping"), questionKey: z.string() })
        .strict(),
      // Un document d'un type donné est ajouté/remplacé/supprimé
      z
        .object({
          source: z.literal("documentType"),
          documentType: z.string(),
        })
        .strict(),
    ]),
    /** Portée de l'invalidation */
    invalidate: z.discriminatedUnion("scope", [
      z.object({ scope: z.literal("linkedEvidence") }).strict(),
      z
        .object({ scope: z.literal("evidenceTypes"), keys: z.array(z.string()).min(1) })
        .strict(),
      z
        .object({ scope: z.literal("requirements"), keys: z.array(z.string()).min(1) })
        .strict(),
      /** Cas nucléaire : ex. changement de raison sociale */
      z.object({ scope: z.literal("all") }).strict(),
    ]),
  })
  .strict();

/* -------------------------------------------------------------------------- */
/* 7. Template racine                                                         */
/* -------------------------------------------------------------------------- */

const templateMetaSchema = z
      .object({
        key: z.string().regex(/^[a-z][a-z0-9-]*$/), // "qualiopi"
        name: z.string(),                            // "Qualiopi (RNQ)"
        authority: z.string(),                       // "Ministère du Travail / ISQ..."
        version: z.string(),                         // "2026.1" — figé au snapshot
        referentialVersion: z.string().optional(),   // "Guide de lecture v9"
        description: z.string().optional(),
        /** Durée du cycle en mois (Qualiopi : 36) — pilote la phase maintien */
        cycleMonths: z.number().int().positive().optional(),
        /**
         * Échelle de gradation des écarts, PROPRE AU RÉFÉRENTIEL — aucune
         * valeur n'est codée dans le runtime. Qualiopi : majeure/mineure ;
         * ISO 14001 : majeure/mineure/observation. Un verdict `anomaly` peut
         * porter une de ces clés ; la readiness ventile les compteurs par
         * sévérité et `blocking` dit lesquelles empêchent la certification.
         * Vide = pas de gradation : toute anomalie est bloquante.
         */
        nonConformitySeverities: z
          .array(
            z
              .object({
                key: z.string().regex(/^[a-z][a-z0-9_-]*$/),
                label: z.string(),
                blocking: z.boolean(),
              })
              .strict()
          )
          .default([]),
  })
  .strict();

const templateShapeBase = {
  meta: templateMetaSchema,
  scoping: z.array(scopingQuestionSchema).min(1),
  documentTypes: z.array(documentTypeSchema),
  evidenceTypes: z.array(evidenceTypeSchema).min(1),
  requirementGroups: z.array(requirementGroupSchema).min(1),
  invalidationRules: z.array(invalidationRuleSchema).default([]),
};

/** Format AUTHORED : dataTypes inline OU refs core. Validation structurelle
 *  seulement — l'intégrité référentielle exige la résolution préalable. */
export const authoredTemplateSchema = z
  .object({
    ...templateShapeBase,
    dataTypes: z
      .array(z.union([dataTypeSchema, dataTypeUseSchema]))
      .default([]),
  })
  .strict();

export type AuthoredTemplate = z.infer<typeof authoredTemplateSchema>;

/** Format RESOLVED (= snapshot) : tout inline, intégrité vérifiée. */
export const certificationTemplateSchema = z
  .object({
    ...templateShapeBase,
    dataTypes: z.array(dataTypeSchema).default([]),
  })
  .strict()
  /* ---- Intégrité référentielle intra-template ---- */
  .superRefine((tpl, ctx) => {
    const docTypeKeys = new Set(tpl.documentTypes.map((d) => d.key));
    const evidenceKeys = new Set(tpl.evidenceTypes.map((p) => p.key));
    const scopingKeys = new Set(tpl.scoping.map((q) => q.key));
    const dataTypes = new Map(tpl.dataTypes.map((d) => [d.key, d]));
    const requirementKeys = new Set(
      tpl.requirementGroups.flatMap((c) => c.requirements.map((i) => i.key))
    );

    const collectEvidenceRefs = (e: SufficiencyExpr, acc: string[]) => {
      if ("evidence" in e) acc.push(e.evidence);
      else if ("all" in e) e.all.forEach((c) => collectEvidenceRefs(c, acc));
      else e.any.forEach((c) => collectEvidenceRefs(c, acc));
      return acc;
    };
    const collectVars = (c: Condition, acc: string[]): string[] => {
      if ("var" in c) acc.push(c.var);
      else if ("all" in c) c.all.forEach((x) => collectVars(x, acc));
      else if ("any" in c) c.any.forEach((x) => collectVars(x, acc));
      else collectVars(c.not, acc);
      return acc;
    };
    const checkVar = (v: string, path: (string | number)[]) => {
      if (v.startsWith("scoping.")) {
        const qk = v.slice("scoping.".length).split(".")[0];
        if (!scopingKeys.has(qk))
          ctx.addIssue({
            code: "custom",
            path,
            message: `question de scoping inconnue: ${qk}`,
          });
      } else if (v.startsWith("data.")) {
        const [dtKey, fieldKey] = v.slice("data.".length).split(".");
        const dt = dataTypes.get(dtKey);
        if (!dt)
          ctx.addIssue({
            code: "custom",
            path,
            message: `dataType inconnu: ${dtKey}`,
          });
        else if (fieldKey && !dt.fields.some((f) => f.key === fieldKey))
          ctx.addIssue({
            code: "custom",
            path,
            message: `champ inconnu sur ${dtKey}: ${fieldKey}`,
          });
      }
    };

    // scoping : visibleIf → variables existantes
    tpl.scoping.forEach((q, i) => {
      if (q.visibleIf)
        collectVars(q.visibleIf, []).forEach((v) =>
          checkVar(v, ["scoping", i, "visibleIf"])
        );
    });

    // evidenceTypes → documentTypes et dataTypes existants
    tpl.evidenceTypes.forEach((p, i) => {
      p.acceptedDocumentTypes.forEach((dt) => {
        if (!docTypeKeys.has(dt))
          ctx.addIssue({
            code: "custom",
            path: ["evidenceTypes", i, "acceptedDocumentTypes"],
            message: `documentType inconnu: ${dt}`,
          });
      });
      p.dataBindings.forEach((b, bi) => {
        if (!dataTypes.has(b.dataType))
          ctx.addIssue({
            code: "custom",
            path: ["evidenceTypes", i, "dataBindings", bi],
            message: `dataType inconnu: ${b.dataType}`,
          });
      });
    });

    // exigences → éléments de preuve existants + variables valides
    tpl.requirementGroups.forEach((c, ci) =>
      c.requirements.forEach((ind, ii) => {
        const basePath = ["requirementGroups", ci, "requirements", ii];
        const exprs = [
          ind.sufficiency.default,
          ...ind.sufficiency.overrides.map((o) => o.expr),
        ];
        exprs
          .flatMap((e) => collectEvidenceRefs(e, []))
          .forEach((ref) => {
            if (!evidenceKeys.has(ref))
              ctx.addIssue({
                code: "custom",
                path: [...basePath, "sufficiency"],
                message: `evidenceType inconnu: ${ref}`,
              });
          });
        const conds: Condition[] = [];
        if (ind.applicability !== true) conds.push(ind.applicability);
        ind.sufficiency.overrides.forEach((o) => conds.push(o.when));
        conds
          .flatMap((cd) => collectVars(cd, []))
          .forEach((v) => checkVar(v, basePath));
      })
    );

    // règles d'invalidation → refs existantes
    tpl.invalidationRules.forEach((r, ri) => {
      const path = ["invalidationRules", ri];
      const on = r.on;
      if (on.source === "data") {
        const dt = dataTypes.get(on.dataType);
        if (!dt)
          ctx.addIssue({
            code: "custom",
            path,
            message: `dataType inconnu: ${on.dataType}`,
          });
        else if (on.field && !dt.fields.some((f) => f.key === on.field))
          ctx.addIssue({
            code: "custom",
            path,
            message: `champ inconnu sur ${on.dataType}: ${on.field}`,
          });
      }
      if (r.on.source === "scoping" && !scopingKeys.has(r.on.questionKey))
        ctx.addIssue({
          code: "custom",
          path,
          message: `question de scoping inconnue: ${r.on.questionKey}`,
        });
      if (r.on.source === "documentType" && !docTypeKeys.has(r.on.documentType))
        ctx.addIssue({
          code: "custom",
          path,
          message: `documentType inconnu: ${r.on.documentType}`,
        });
      if (r.invalidate.scope === "evidenceTypes")
        r.invalidate.keys.forEach((k) => {
          if (!evidenceKeys.has(k))
            ctx.addIssue({
              code: "custom",
              path,
              message: `evidenceType inconnu: ${k}`,
            });
        });
      if (r.invalidate.scope === "requirements")
        r.invalidate.keys.forEach((k) => {
          if (!requirementKeys.has(k))
            ctx.addIssue({
              code: "custom",
              path,
              message: `exigence inconnue: ${k}`,
            });
        });
    });
  });

export type CertificationTemplate = z.infer<typeof certificationTemplateSchema>;

/* -------------------------------------------------------------------------- */
/* 7bis. Résolution authored → resolved (exécutée AU SNAPSHOT)                */
/* -------------------------------------------------------------------------- */

export interface CoreCatalogInput {
  version: string;
  types: Record<string, Omit<z.infer<typeof dataTypeSchema>, "origin">>;
}

/**
 * Remplace les refs `{ use: "core.x" }` par les définitions du catalogue,
 * fusionne les extraFields, pose `origin`. Lève une Error sur ref inconnue,
 * collision de clé ou collision de champ. Le résultat doit ensuite passer
 * `certificationTemplateSchema` (qui vérifie l'intégrité référentielle).
 */
export function resolveTemplate(
  authored: AuthoredTemplate,
  catalog: CoreCatalogInput
): unknown {
  const resolved = authored.dataTypes.map((dt) => {
    if (!("use" in dt)) return dt;
    const key = dt.use.slice("core.".length);
    const def = catalog.types[key];
    if (!def)
      throw new Error(
        `Réf core inconnue: ${dt.use} (catalogue v${catalog.version})`
      );
    for (const f of dt.extraFields ?? []) {
      if (def.fields.some((cf) => cf.key === f.key))
        throw new Error(
          `extraField '${f.key}' entre en collision avec un champ core de ${dt.use}`
        );
    }
    return {
      ...def,
      label: dt.label ?? def.label,
      description: dt.description ?? def.description,
      sources: dt.sources ?? def.sources,
      fields: [...def.fields, ...(dt.extraFields ?? [])],
      origin: { catalog: "core", key, version: catalog.version },
    };
  });
  const seen = new Set<string>();
  for (const dt of resolved) {
    if (seen.has(dt.key))
      throw new Error(`Clé de dataType en double après résolution: ${dt.key}`);
    seen.add(dt.key);
  }
  return { ...authored, dataTypes: resolved };
}

/* -------------------------------------------------------------------------- */
/* 8. Contrat du registry de validateurs (implémenté dans le repo)            */
/* -------------------------------------------------------------------------- */

export interface EvidenceValidationInput {
  evidenceTypeKey: string;
  /** Markdown produit par anydoc (kind=document) ou payload (kind=data/url) */
  content: string | Record<string, unknown>;
  /** Contexte projet : scoping, entité, données liées, template snapshot */
  context: {
    scoping: Record<string, unknown>;
    entity: { siret: string; legalName: string; [k: string]: unknown };
    /** Enregistrements des dataTypes liés (dataBindings), par clé */
    data: Record<string, unknown[] | Record<string, unknown>>;
    requirementRefs: string[]; // exigences que cet élément sert
  };
  config: Record<string, unknown>; // validatorRef.config, validé au boot
}

export interface EvidenceValidationVerdict {
  outcome: "conform" | "anomaly" | "error";
  confidence?: number; // 0..1 (validateurs LLM)
  /**
   * Gradation de l'écart, si outcome=anomaly et si le référentiel déclare une
   * échelle : une clé de `meta.nonConformitySeverities`. Ne pas confondre avec
   * `findings[].severity`, qui gradue un constat interne au validateur.
   */
  anomalySeverity?: string;
  findings: Array<{ severity: "info" | "warning" | "blocker"; message: string }>;
  /** Traçabilité : modèle, version de prompt, coût — logué dans l'event */
  meta?: Record<string, unknown>;
}

export interface EvidenceValidator {
  key: string; // "llm.evidence-analysis"
  configSchema: z.ZodType<unknown>; // valide validatorRef.config au boot
  validate(input: EvidenceValidationInput): Promise<EvidenceValidationVerdict>;
}
