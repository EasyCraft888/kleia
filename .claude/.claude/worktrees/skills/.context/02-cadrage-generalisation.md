# QualiControl — Cadrage : généralisation & dé-risquage (août 2026)

Issu d'une session de grilling sur `CLAUDE.md` + `.context/`, avant la
première ligne de code. Complète `01-decisions.md` : les décisions ci-dessous
sont **actées** et doivent y être reportées, ainsi que dans les artefacts
concernés (voir §Impacts, en fin de fichier).

**Intention** — Valider que le moteur générique tient debout sur autre chose
que Qualiopi, et que le pari LLM est mesurable, avant d'écrire T1.

---

## Décisions prises

| Décision | Raison |
|---|---|
| Contrainte LLM = **endpoint EU sous DPA**, open *ou* propriétaire | « Open source » était une habitude, pas une contrainte. L'arbitrage se fait par éval, pas par principe. |
| Harness d'éval **paramétré par modèle** dès le départ (`--model`) | Le benchmark multi-modèles est une exigence produit ; le cache de verdicts porte déjà `model` dans sa clé. |
| Corpus d'éval : verdict attendu **+ citation exacte**, prise sur la version pseudonymisée | Sans citation attendue, l'ancrage (défense anti-hallucination et anti-injection) n'est pas testable : un modèle qui a raison par hasard passe le gate CI. |
| Corpus **pseudonymisé**, pas anonymisé | Choix assumé : reste dans le champ du RGPD ⇒ accord écrit des OF requis, tag « OF source » par cas pour le droit à l'effacement. |
| Corpus stocké en **bucket R2 privé**, jamais en clair dans git | L'historique git est irréversible (clones, forks). R2 est déjà dans la stack : révocable, purgeable, téléchargé par la CI via credentials. Le repo ne contient que le harness. |
| Benchmarks limités aux **providers sous DPA** | Conséquence directe de la pseudonymisation : envoyer le corpus = transfert de données personnelles. |
| OCR = **second adapter derrière `DocumentConverter`** (VLM EU) | Pas de module maison, pas de TensorFlow (qui n'est pas un moteur d'OCR). Même port, même queue `convert`, même event, même markdown en sortie. Le bridage du parallélisme est déjà de la config de concurrency par queue. Reste hors MVP. |
| **Pas d'extraction structurée par documentType** au MVP | Le markdown est l'interface ; la sortie du validateur est déjà une structure Zod ancrée par citations. Une 2ᵉ passe LLM ajouterait deux prompts, deux caches, deux budgets — et des extractions fausses silencieuses (JSON valide, contenu faux, sans ancrage). Reviendra avec les contrôles croisés, portée par le template. |
| **Transition d'attestation humaine** `expected → conform \| anomaly` via `review.completed` de provenance `human`, sans LLM | Sans elle : scans, conversions échouées et exigences non documentaires (entretien, observation) sont des culs-de-sac définitifs — élément `expected` à vie, exigence `pending` à vie, aucune action utilisateur possible. **Garde-fou obligatoire** : comptage séparé dans la readiness (« 24 satisfaits, dont 5 sur attestation manuelle non vérifiée »), sinon l'utilisateur coche sa checklist en vert seul et arrive à l'audit rassuré à tort. |
| **Généralisation avant T2**, dictée par ISO 14001 (certification n°2, expertise interne) : `evidenceType.kind += "attestation"` et `meta.nonConformitySeverities` | Une norme de système de management se prouve largement par **entretien et observation terrain** — des preuves qui ne seront jamais des documents. Et ses écarts sont **gradués** (majeure / mineure / observation), gradation que Qualiopi réclamait déjà via `nonConformityNotes`. Fait maintenant = des docs ; après T2 = le schéma, les snapshots figés, le recompute et une migration. |
| **NON retenu : `{ atLeast: n, of: [...] }`** dans `SufficiencyExpr` | Seule Qualibat le justifiait (compter N références de chantiers ≥ X €). Qualibat écartée du périmètre, plus aucun cas réel ne le demande — le garder serait la généralisation-sans-second-cas qu'on s'interdit. Réouverture au premier référentiel à comptage de pièces : un membre d'union dans `sufficiencySchema` + un cas dans le recompute. |
| **Tests E2E sur une certification fictive**, pas Qualiopi | L'invariant n°2 (généricité) devient une propriété vérifiée mécaniquement au lieu d'une discipline : une clé Qualiopi qui fuit dans le runtime casse l'E2E. Le template de test permet en plus les cas tordus que Qualiopi n'a pas. |
| **Scoring pondéré : toujours hors scope**, mais rangé au bon étage | Un score n'est pas une preuve et ne concerne pas le validateur (qui juge un élément isolé) : il vit dans `SufficiencyExpr` + `recompute` + agrégation de certification. Le croire « petit » mènerait à sous-estimer son coût le jour où il reviendra. |

---

## Hypothèses assumées

- **~<30 % de scans** dans les documents existants — estimation à vue de nez,
  **non mesurée**. La mesure est bon marché (absence de police embarquée /
  de couche texte) et arbitre la réouverture de l'OCR.
- **Aucun benchmark n'a montré** qu'un modèle atteint un `anomalyRecall`
  exploitable. Aucun seuil chiffré n'a été fixé.
- **ISO 14001 se mappe sur le format authored sans autre ajout que v0.4** —
  à vérifier en écrivant 3 ou 4 exigences réelles. Point ouvert connu : une NC
  mineure est tolérée *sous plan d'action* ; reste à voir si le plan d'action
  est un concept à part entière ou seulement une attestation + une sévérité
  non bloquante. Ne pas trancher avant le mapping.
- Les OF concernés **accepteront de donner un accord écrit** pour l'usage de
  leurs documents comme corpus.

---

## Contraintes

- **RGPD** : le corpus est de la donnée personnelle (pseudonymisé ≠ anonymisé,
  cf. considérant 26 : la raison sociale, l'intitulé de formation, les dates
  et le lieu restent des quasi-identifiants). Providers sous DPA uniquement.
  L'anonymisation regex de production ne couvre pas les noms propres ⇒
  `humanReview: always` sur les evidenceTypes nominatifs.
- **Un seul expert par certification** : Romain (Qualiopi), Grégoire — ancien
  auditeur (ISO 14001). Chemin critique humain, à une personne près.
- **« Élégance de la simplicité »** posée comme critère d'arbitrage explicite.
  A servi à écarter TensorFlow, l'extraction structurée par documentType et le
  moteur de scoring. À réutiliser tel quel pour les arbitrages suivants.

---

## Risques / questions ouvertes

- **Pas de baseline `anomalyRecall`, pas de plan B.** Branche laissée ouverte
  volontairement. Si ça tourne mal : le produit se découvre à T4 comme une
  aide à la préparation et non un juge, après plusieurs semaines de code.
- **Accord OF non obtenu** : bloque la constitution légale du corpus, donc
  tout benchmark.
- **Ratio de scans non mesuré** : au-delà de ~30 %, « pas d'OCR au MVP » se
  rouvre.
- **Inbox de revue** unifiée ou séparée par contexte — déjà ouvert dans
  `01-decisions.md`, rendu plus aigu par les tâches « conversion impossible »,
  dont la cause est workspace et la conséquence visible au niveau projet.

---

## Hors scope

Scoring pondéré et seuils statistiques · nœud de comptage `atLeast` ·
extraction structurée par documentType · OCR au MVP · module OCR maison ·
Qualibat · seconde certification **commerciale** avant que Qualiopi tienne
debout · plus la liste existante de `CLAUDE.md`.

ISO 14001 n'est PAS un second marché : c'est le second cas qui prouve la
généricité. Un second marché voudrait dire un second corpus annoté, une
seconde baseline d'éval et un second segment à démarcher.

---

## Tranche

**T1 inchangé.**

**Avant T2** — mise à jour `.context` (généralisation `kind` / `atLeast` /
sévérité / attestation). C'est du document, pas du code.

**T2 étendu — Definition of Done :**

Créer un projet depuis un **template fictif non-Qualiopi** ⇒ checklist
instanciée + readiness calculée, avec au moins :
- un élément `kind: attestation` satisfait **sans aucun appel LLM**, compté
  dans `readiness.attested` et non confondu avec les éléments vérifiés ;
- une échelle `nonConformitySeverities` déclarée, une anomalie gradée, et
  `readiness.byAnomalySeverity` qui la ventile — sans qu'aucune clé du
  référentiel n'apparaisse dans le code du runtime.

Chaîne d'events corrélée visible dans le log :

```
template.published → project.created → evidence.instantiated*
  → evidence.attested → evidence.status.changed
  → requirement.status.changed → certification.status.changed
```

Test E2E vert : HTTP → worker → DB.

---

## Impacts `.context` (même commit)

| Artefact | Quoi |
|---|---|
| `01-decisions.md` | §LLM (EU/DPA, pas « open source ») · §Prompts & évals (corpus pseudonymisé, hors git, R2) · §Templates (frontière de généricité + `atLeast`) · §Runtime (attestation humaine) · §En suspens (baseline `anomalyRecall` à fixer) |
| `20-template-schema.ts` | v0.4 : `kind += "attestation"` (+ règles de cohérence), `meta.nonConformitySeverities`, `anomalySeverity` sur le verdict |
| `30-runtime.design.md` §4.1/§4.2 | Transition d'attestation ; gradation des écarts ; readiness ventilée |
| `31-events.catalog.md` | Event `evidence.attested` (48e) ; sévérité sur `review.completed` ; règle transverse n°5 étendue à la gradation |
| `32-runtime-schema.drizzle.ts` | `evidence_items.anomaly_severity` et `.attestation` ; `readiness.attested` + `.byAnomalySeverity` |
| `README.md` | Ligne `02`, compte d'événements, schéma en v0.4 |
| `CLAUDE.md` | Invariant 5 (attestation), RGPD (EU sous DPA), hors scope, E2E sur template fictif |

*(Note : la mention « cas annotés dans `evals/` » qui devient fausse est dans
`01-decisions.md`, pas dans le README — corrigée là-bas.)*
