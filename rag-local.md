# RAG local pour Kleia, dans l'esprit SQLite

Objectif : une recherche sémantique sur les données de l'utilisateur (notes, mails, fichiers, mémoire), dans un fichier local, sans CGO et sans serveur à lancer.

## Le constat

- On utilise `modernc.org/sqlite` v1.62.0, la version de SQLite en pur Go.
- Cette version contient le paquet `modernc.org/sqlite/vec`. Il embarque **sqlite-vec v0.1.9**, compilé en Go comme le reste. Vérifié dans le cache de modules : il existe pour darwin arm64/amd64, linux et windows, donc nos trois cibles desktop.
- Il s'active avec une seule ligne :

  ```go
  import (
      _ "modernc.org/sqlite"
      _ "modernc.org/sqlite/vec"
  )
  ```

  Toutes les connexions ont alors la table virtuelle `vec0` et les fonctions de distance.
- On a déjà FTS5 pour la recherche plein texte (`internal/adapters/sqlite/search.go`). On a donc les deux moitiés d'une recherche hybride au même endroit.

## 1. Stockage : sqlite-vec dans l'adaptateur SQLite existant

```sql
CREATE TABLE chunks (
    id          INTEGER PRIMARY KEY,
    source_kind TEXT,     -- note, email, file, memory...
    source_ref  TEXT,     -- identifiant de la source
    text        TEXT,
    model       TEXT,     -- modèle d'embedding utilisé
    created_at  INTEGER
);
CREATE VIRTUAL TABLE chunks_fts USING fts5(text, content='chunks', content_rowid='id');
CREATE VIRTUAL TABLE chunks_vec USING vec0(embedding float[384]);  -- rowid = chunks.id ; 384 = multilingual-e5-small
```

- **Recherche hybride** en trois étapes : top-k vectoriel (`chunks_vec`), top-k BM25 (`chunks_fts`), puis une fusion RRF (Reciprocal Rank Fusion) faite en Go. Il n'y a pas de dépendance nouvelle ni de binaire en plus.
- sqlite-vec 0.1.x fait une **recherche exhaustive**, sans index approché. Pour le corpus d'une seule personne (de l'ordre de 10⁴ à quelques 10⁵ morceaux), ça reste rapide, surtout en quantifiant en int8 ou en binaire. On ne passera à autre chose que si on mesure un vrai problème.
- **Fichier séparé** `knowledge.db`. C'est une donnée dérivée qu'on peut reconstruire : on peut le supprimer ou le réindexer quand on change de modèle sans toucher aux conversations ni au journal.

## 2. Les embeddings : c'est là que se joue le « local »

SQLite range les vecteurs, mais il faut un modèle pour les calculer. **Règle : l'embedding ne dépend d'aucun fournisseur de LLM** (ni LM Studio, ni OpenRouter, ni un service cloud). Le modèle tourne dans le processus de Kleia, en pur Go, pour garder `CGO_ENABLED=0` sur darwin, linux et windows, en amd64 et arm64.

On ajoute un port `Embedder` dans `internal/ports`, avec **un seul adaptateur : un modèle intégré**. Il n'y a pas d'adaptateur `/v1/embeddings`.

### Le modèle : `multilingual-e5-small`

- Multilingue (FR et EN mélangés), 384 dimensions, entrée limitée à 512 tokens, licence MIT.
- Environ 470 Mo en float32, environ 120 Mo en int8.
- Il attend un préfixe : `query: ` pour une question, `passage: ` pour un morceau indexé. Sans lui, la qualité baisse sans erreur visible. C'est l'adaptateur qui l'ajoute, pas l'appelant.

### Le moteur : les bibliothèques comparées

| Bibliothèque | Principe | Pour | Contre |
|---|---|---|---|
| [rembed](https://github.com/rostamlabs/rembed) (Apache-2.0) | Transformeur en pur Go, lit les safetensors | Sorties validées contre PyTorch/ONNX pour `multilingual-e5-small`, `paraphrase-multilingual-MiniLM` et `embeddinggemma-300m`. Tokenizers en pur Go (WordPiece, SentencePiece, BPE). Charge un dossier local. Annonce la vitesse d'ONNX Runtime sur amd64 (AVX2) | Projet jeune : 12 étoiles, un seul auteur, v0.3.0. Rien n'est dit sur arm64, darwin ni windows |
| [hugot](https://github.com/knights-analytics/hugot), backend Go (Apache-2.0) | Exécute un ONNX avec GoMLX | Projet suivi : 665 étoiles, v0.8.6 du 11 novembre 2026. Charge un dossier local, téléchargement désactivable (`NODOWNLOAD`) | Le backend Go est annoncé pour des petits modèles et des petits lots. Aucun modèle multilingue n'est cité comme testé. Testé seulement sur linux/amd64 |
| [go-potion](https://github.com/trengrj/go-potion) (MIT) | Embeddings statiques (model2vec) : une moyenne de vecteurs de tokens, sans transformeur | Très rapide (des dizaines de milliers de vecteurs par seconde sur un cœur). Assembleur NEON et AVX2, plus un repli en Go | Qualité inférieure à un transformeur. Le modèle multilingue pèse 531 Mo. Pas de chargement depuis un dossier local documenté |
| [yzma](https://github.com/hybridgroup/yzma) (Apache-2.0) | llama.cpp appelé par purego, sans CGO | Accélération GPU, tous les modèles GGUF | **Écarté** : il faut livrer les bibliothèques natives de llama.cpp, et ni macOS amd64 ni Windows arm64 ne sont dans la liste des plateformes |

Écartés aussi : ONNX Runtime (CGO et bibliothèque native), [go-sentex](https://github.com/edgetools/go-sentex) (un seul modèle, anglais).

### Le choix

- **rembed en premier**, parce que c'est le seul à avoir validé des modèles multilingues et à charger un dossier local sans réseau.
- **hugot en repli.** Les deux moteurs exécutent le même modèle. Un essai doit confirmer qu'ils donnent les mêmes vecteurs ; si c'est le cas, on peut changer de moteur derrière le port sans réindexer.
- Le risque de rembed (un seul auteur) est limité : la licence est Apache-2.0 et il ne dépend que de la bibliothèque standard et de `golang.org/x`, donc on peut le figer ou le forker.
- go-potion reste une option si le transformeur est trop lent sur les petites machines.

### La livraison du modèle

Le fichier du modèle ne doit pas non plus dépendre d'un tiers au moment de l'usage. Deux façons de faire, à trancher :

- **Dans l'installeur** : environ 120 Mo de plus en int8, mais la recherche marche hors ligne dès le premier lancement.
- **Téléchargé au premier usage** depuis nos propres fichiers de release, avec vérification du SHA-256. L'installeur reste léger, mais il faut du réseau une fois.

Il faut enregistrer le `model` et les dimensions avec chaque morceau. Changer de modèle oblige à tout réindexer.

## 3. Place dans l'hexagone

- `ports.Embedder` et `ports.KnowledgeIndex` (indexer / chercher / oublier une source), implémentés par `internal/adapters/sqlite`.
- Un module `knowledge` qui expose l'outil `knowledge.search`. Il passe par le cœur de sécurité comme tous les outils (politique → Command → journal, ADR 0005).
- L'ingestion des fichiers passe par `fsguard` : on n'indexe que les dossiers autorisés.
- `memory.search` (le module `internal/modules/memory`, encore vide) peut utiliser le même index.

## 4. Deux points de sécurité à ne pas rater

- **Le contenu récupéré n'est pas fiable.** Les mails et les pages web sont un vecteur d'injection de prompt. Ce contenu doit déclencher le **bandeau de contamination** du design brief, comme une sortie d'outil.
- **Droit à l'oubli.** Effacer une source (un mail supprimé, un dossier retiré des autorisations) doit aussi effacer ses morceaux dans l'index.

## 5. Prochaines étapes

1. **Essai du moteur d'embedding** : faire tourner `multilingual-e5-small` avec rembed puis avec hugot (backend Go), en `CGO_ENABLED=0`, sur les six cibles (darwin, linux, windows × amd64, arm64). Mesurer le temps par morceau, la mémoire, et l'écart avec les vecteurs de référence Python. C'est le point le moins sûr du plan : aucune des deux bibliothèques ne dit être testée sur arm64 ni sur windows.
2. **Essai du stockage** : mesurer le temps d'une recherche sur 100k vecteurs avec `modernc.org/sqlite/vec` (384 dimensions, en float32 puis en int8), pour que la décision s'appuie sur des chiffres.
3. **ADR** : sqlite-vec avec modernc, port `Embedder` avec modèle intégré et sans fournisseur de LLM, fichier d'index séparé. Ajouter une ligne dans `docs/adr/README.md` et une entrée dans la barre latérale `docs/.vitepress/config.mts`.
4. **Épic RAG** dans le backlog (« Kleia – Backlog V0 »), découpé en tickets : port et adaptateur d'embeddings, index SQLite hybride, ingestion (notes, mails, fichiers), outil `knowledge.search`, effacement des sources.

## Annexe : essai de performance (2026-11-21)

Machine : Apple M4 Pro, Go 1.27.4, `modernc.org/sqlite` v1.62.0 + `modernc.org/sqlite/vec` (sqlite-vec 0.1.9). 100 000 vecteurs unitaires **aléatoires**, 20 requêtes top-10, rappel mesuré par rapport à une recherche exacte.

| Variante | Dim | Insertion | Fichier | Requête (moy.) | Rappel@10 |
|---|---|---|---|---|---|
| vec0 float32 cosinus | 768 | 9,4 s | 311 Mo | 141 ms | 1,00 |
| vec0 int8 | 768 | 2,4 s | 79 Mo | 107 ms | 0,98 |
| vec0 bit (binaire) | 768 | 1,0 s | 12 Mo | 3,9 ms | 0,06* |
| vec0 float32 cosinus | 1024 | 18,2 s | 414 Mo | 190 ms | 1,00 |
| vec0 int8 | 1024 | 2,0 s | 105 Mo | 127 ms | 0,96 |
| vec0 bit (binaire) | 1024 | 1,1 s | 15 Mo | 6,3 ms | 0,07* |
| bit + reclassement float32, 500 candidats | 768 | 3,0 s | 423 Mo | 115 ms | 0,48* |
| Go pur en mémoire (référence, tri complet) | 768 | — | — | 112 ms | 1,00 |

\* Des vecteurs aléatoires sont le pire cas pour la quantification binaire. De vrais embeddings ont une structure et donnent un rappel bien meilleur. Il faut mesurer avec de vrais embeddings avant de conclure sur le binaire.

**Lecture :**
- **100k vecteurs : environ 100 à 190 ms par recherche exhaustive.** C'est acceptable pour un appel d'outil, quand le LLM met plusieurs secondes à répondre, mais trop lent pour une recherche à chaque frappe.
- **Le coût est linéaire.** À 1M de morceaux, on passerait à 1 à 2 s. Il faudrait alors réduire le nombre de vecteurs parcourus : filtrer par type de source avant la recherche (partition keys / colonnes de métadonnées de vec0), ou faire un premier tri en binaire puis reclasser.
- **int8 est le bon défaut** : fichier 4 fois plus petit, un peu plus rapide, et rappel de 0,96 à 0,98. Le gain de vitesse reste modeste parce que le C transpilé par modernc n'a pas de SIMD : il va à peu près à la vitesse d'une boucle Go.
- **L'insertion n'est pas le goulot.** Calculer 100k embeddings avec LM Studio prendra des minutes, voire des heures. L'indexation doit tourner en tâche de fond et pouvoir reprendre où elle s'est arrêtée.
- **Le reclassement via une jointure SQL coûte cher** : il lit un blob par candidat. Si on adopte le binaire, il vaudra mieux reclasser en Go, à partir de vecteurs gardés en mémoire.

Prochaine mesure utile : refaire le test binaire avec de vrais embeddings (LM Studio + nomic-embed-text ou bge-m3) sur un corpus réel.

## Sources

- [modernc.org/sqlite/vec (pkg.go.dev)](https://pkg.go.dev/modernc.org/sqlite@v1.59.0/vec)
- [modernc.org/sqlite Now Supports sqlite-vec (Gorse)](https://gorse.io/posts/sqlite-vec)
- [viant/sqlite-vec](https://pkg.go.dev/github.com/viant/sqlite-vec@v0.1.1)
- [go-again/sqlite](https://github.com/go-again/sqlite)
- [sqlite-vec (asg017)](https://github.com/asg017/sqlite-vec)
- [rembed](https://github.com/rostamlabs/rembed)
- [hugot](https://github.com/knights-analytics/hugot)
- [go-potion](https://github.com/trengrj/go-potion)
- [yzma](https://github.com/hybridgroup/yzma)
- [go-sentex](https://github.com/edgetools/go-sentex)
