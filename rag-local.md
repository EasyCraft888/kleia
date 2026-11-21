# RAG local pour Kleia, dans l'esprit SQLite

Objectif : une recherche sémantique sur les données de l'utilisateur (notes, mails, fichiers, mémoire), dans un fichier local, utilisable à 100 % sans fournisseur de LLM et sans rien que l'utilisateur doive installer ou lancer lui-même.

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
CREATE VIRTUAL TABLE chunks_vec USING vec0(embedding float[768]);  -- rowid = chunks.id ; 768 = taille native de Granite, réductible à 384
```

- **Recherche hybride** en trois étapes : top-k vectoriel (`chunks_vec`), top-k BM25 (`chunks_fts`), puis une fusion RRF (Reciprocal Rank Fusion) faite en Go. Il n'y a pas de dépendance nouvelle ni de binaire en plus.
- sqlite-vec 0.1.x fait une **recherche exhaustive**, sans index approché. Pour le corpus d'une seule personne (de l'ordre de 10⁴ à quelques 10⁵ morceaux), ça reste rapide, surtout en quantifiant en int8 ou en binaire. On ne passera à autre chose que si on mesure un vrai problème.
- **Fichier séparé** `knowledge.db`. C'est une donnée dérivée qu'on peut reconstruire : on peut le supprimer ou le réindexer quand on change de modèle sans toucher aux conversations ni au journal.

## 2. Les embeddings : c'est là que se joue le « local »

SQLite range les vecteurs, mais il faut un modèle pour les calculer. **Règle : l'embedding doit toujours pouvoir se faire à 100 % en local**, sans LM Studio, OpenRouter ni service cloud. Un fournisseur reste possible, mais c'est un choix de l'utilisateur, jamais une nécessité. Pour le mode local, Kleia livre et pilote lui-même le moteur et le modèle, sur darwin, linux et windows, en amd64 et arm64. Le moteur n'a pas à être en Go : la compilation croisée se fait déjà avec `CGO_ENABLED=1` (`build/docker/Dockerfile.cross`).

On ajoute un port `Embedder` dans `internal/ports`, avec deux adaptateurs :

- **Le moteur local livré avec Kleia.** C'est le défaut, et il doit toujours suffire : Kleia marche à 100 % en local sans rien configurer.
- **Un fournisseur compatible `/v1/embeddings`**, au choix de l'utilisateur (LM Studio, OpenRouter, autre). `llama-server` parle le même protocole, donc les deux adaptateurs partagent le même client HTTP.

Deux conséquences du choix laissé à l'utilisateur :

- Changer d'embedder oblige à tout réindexer, puisque les vecteurs de deux modèles ne se comparent pas. L'interface doit l'annoncer avant de valider.
- Avec un fournisseur distant, le contenu des fichiers indexés quitte la machine. L'interface doit le dire clairement au moment du choix.

### Le moteur local : `llama-server` de llama.cpp, lancé par Kleia

Kleia lance `llama-server --embeddings` comme processus enfant, lui parle en local, et l'arrête. L'utilisateur ne voit rien.

**Le binaire est embarqué dans le nôtre.** Au build, le `llama-server` de la cible est inclus dans l'exécutable de Kleia (`go:embed`, un fichier par cible choisi par contrainte de build). Au premier besoin, Kleia l'écrit dans son dossier de données, vérifie son SHA-256 et le lance. Il n'y a donc pas de second binaire à signer dans la chaîne de build.

**Le processus ne tourne que quand il sert.** Kleia le démarre à la première demande d'embedding et l'arrête ensuite. Mieux vaut l'arrêter après un court délai d'inactivité (par exemple une minute) plutôt qu'après chaque appel : une indexation enchaîne des milliers d'appels, et plusieurs recherches de suite paieraient sinon le chargement du modèle à chaque fois. Le temps de démarrage à froid n'est pas mesuré ; c'est lui qui fixera le bon délai.

- **Licence MIT**, projet de référence pour l'inférence locale (v1.0.0 du 13 novembre 2026).
- **Des binaires CPU officiels existent pour nos six cibles**, de 13 à 25 Mo chacun (build `b12359`) : macOS arm64 et x64, Windows x64 et arm64, Linux x64 et arm64. Des variantes Vulkan existent pour Windows et Linux.
- **Rien n'est exposé au réseau** : `--host` accepte un chemin de socket UNIX (`.sock`), et `--api-key` protège l'accès. `--offline` interdit tout téléchargement par le serveur.
- **Presque tous les modèles d'embedding** existent en GGUF, donc changer de modèle ne change pas le moteur.
- L'adaptateur parle à `/v1/embeddings` ; le pooling et la normalisation se règlent par `--pooling` et `--embd-normalize`.

Ce que ça coûte, et ce qui reste à vérifier :

- Un processus à piloter : démarrage à la demande, arrêt après inactivité, relance s'il tombe, pas de processus orphelin si Kleia plante.
- **Le binaire extrait n'est pas signé par nous, et c'est le point le plus risqué.** Sur macOS arm64, un exécutable doit porter au moins une signature ad hoc pour démarrer ; il faut vérifier que le binaire officiel en a une. Sur Windows, un `.exe` non signé écrit puis lancé par une application ressemble à ce que les antivirus et SmartScreen surveillent. Si l'essai montre un blocage, deux sorties : signer quand même ce binaire avec notre certificat (une étape de CI), ou lier llama.cpp dans notre propre exécutable.
- Non vérifié non plus : si `llama-server` a besoin de bibliothèques partagées à côté de lui. Dans ce cas, il faut embarquer et extraire plusieurs fichiers.
- Les binaires sont publiés sur les builds de nuit (`bNNNNN`), pas sur la release `v1.0.0`. Il faut figer un build, le ré-héberger et vérifier son SHA-256.
- Non vérifié : le socket UNIX sous Windows (sinon `127.0.0.1` avec `--api-key`), l'usage de Metal par le binaire macOS arm64, et le contenu exact des archives.

### Les autres moteurs regardés

| Moteur | Verdict | Raison |
|---|---|---|
| [yzma](https://github.com/hybridgroup/yzma) : llama.cpp dans le processus, par purego | Plus tard, peut-être | Même moteur sans processus enfant. Mais l'API C de llama.cpp change souvent (la v1.0.0 retire 35 fonctions), et yzma ne liste ni macOS x64 ni Windows arm64 |
| ONNX Runtime, par [onnxruntime_go](https://github.com/yalue/onnxruntime_go) (MIT, CGO) ou [hugot](https://github.com/knights-analytics/hugot) | Écarté pour l'instant | Sans doute le plus rapide sur CPU pour un encodeur. Mais il faut assembler trois pièces : la bibliothèque partagée (liée à une version précise), le binding, et un tokenizer. [daulet/tokenizers](https://github.com/daulet/tokenizers) n'a pas de bibliothèque précompilée pour Windows, et hugot n'est testé que sur linux/amd64. La liste des plateformes d'ONNX Runtime n'a pas pu être vérifiée |
| [Transformers.js](https://github.com/huggingface/transformers.js) dans la webview (Apache-2.0, v4.3.2) | Écarté | WASM marche partout, mais l'embedding dépendrait d'une fenêtre ouverte, et les données de l'utilisateur passeraient par le frontend au lieu du cœur de sécurité |
| [text-embeddings-inference](https://github.com/huggingface/text-embeddings-inference) (Hugging Face) | Écarté | Pas de binaire Windows |
| fastembed-rs, candle | Écartés | Ce sont des bibliothèques Rust sans binaire publié : il faudrait écrire et compiler notre propre exécutable pour six cibles |

### Le modèle

Les scores viennent des fiches des modèles. Ils ne sont pas comparables entre eux : ce ne sont pas les mêmes bancs d'essai.

| Modèle | Licence | Taille | Dimensions | Entrée max | Score annoncé | Remarque |
|---|---|---|---|---|---|---|
| [granite-embedding-311m-multilingual-r2](https://huggingface.co/ibm-granite/granite-embedding-311m-multilingual-r2) (IBM) | Apache-2.0 | 311 M | 768, réductible à 512, 384, 256, 128 | 32 768 tokens | 65,2 (recherche multilingue MTEB) | Français dans les 52 langues renforcées. Aucun préfixe à ajouter. Pas de GGUF officiel : conversion à faire nous-mêmes |
| [harrier-oss-v1-270m](https://huggingface.co/microsoft/harrier-oss-v1-270m) (Microsoft) | MIT | 270 M | 640 | 32 768 tokens | 66,5 (MTEB v2 multilingue) | Français listé. La question doit porter une instruction. GGUF de la communauté seulement |
| [Qwen3-Embedding-0.6B](https://huggingface.co/Qwen/Qwen3-Embedding-0.6B) | Apache-2.0 | 600 M | jusqu'à 1024, réductible | 32 000 tokens | 64,33 (MTEB multilingue) | Deux fois plus lourd |
| [embeddinggemma-300m](https://huggingface.co/google/embeddinggemma-300m) (Google) | Conditions Gemma | 300 M | 768, réductible | 2 048 tokens | 61,15 (MTEB v2 multilingue) | **Écarté** : accès soumis à l'acceptation des conditions de Google, donc redistribution compliquée |
| [bge-m3](https://huggingface.co/BAAI/bge-m3) | MIT | non indiquée | 1024 | 8 192 tokens | non chiffré sur la fiche | Aucun préfixe. Plus lourd |
| multilingual-e5-small | MIT | petit | 384 | 512 tokens | non vérifié | L'ancien choix : léger, mais d'une génération antérieure |

**Choix : `granite-embedding-311m-multilingual-r2` en premier, `harrier-oss-v1-270m` en challenger.**

- Granite a la licence la plus simple pour un produit, cite le français, n'a pas de préfixe à gérer, et ses vecteurs se réduisent de 768 à 384 sans changer de modèle.
- Harrier annonce un score un peu meilleur, mais sur un autre banc. Seul un essai sur un corpus FR/EN à nous peut les départager.
- Pour les petites machines, IBM publie une version de 97 M en 384 dimensions (60,3 sur le même banc).
- À vérifier d'abord : que la conversion de Granite en GGUF tourne bien dans `llama-server` (la fiche le dit, ce n'est pas testé).

Deux « int8 » existent et sont indépendants : celui des poids du modèle (quantification du GGUF) et celui des vecteurs rangés dans `vec0` (annexe).

### Pistes en pur Go (repli)

Si on veut un jour se passer du processus enfant et de toute bibliothèque native. Ces pistes ne font tourner que de petits modèles comme `multilingual-e5-small`.

| Bibliothèque | Principe | Pour | Contre |
|---|---|---|---|
| [rembed](https://github.com/rostamlabs/rembed) (Apache-2.0) | Transformeur en pur Go, lit les safetensors | Sorties validées contre PyTorch/ONNX pour `multilingual-e5-small`, `paraphrase-multilingual-MiniLM` et `embeddinggemma-300m`. Tokenizers en pur Go (WordPiece, SentencePiece, BPE). Charge un dossier local. Annonce la vitesse d'ONNX Runtime sur amd64 (AVX2) | Projet jeune : 12 étoiles, un seul auteur, v0.3.0. Rien n'est dit sur arm64, darwin ni windows |
| [hugot](https://github.com/knights-analytics/hugot), backend Go (Apache-2.0) | Exécute un ONNX avec GoMLX | Projet suivi : 665 étoiles, v0.8.6 du 11 novembre 2026. Charge un dossier local, téléchargement désactivable (`NODOWNLOAD`) | Le backend Go est annoncé pour des petits modèles et des petits lots. Aucun modèle multilingue n'est cité comme testé. Testé seulement sur linux/amd64 |
| [go-potion](https://github.com/trengrj/go-potion) (MIT) | Embeddings statiques (model2vec) : une moyenne de vecteurs de tokens, sans transformeur | Très rapide (des dizaines de milliers de vecteurs par seconde sur un cœur). Assembleur NEON et AVX2, plus un repli en Go | Qualité inférieure à un transformeur. Le modèle multilingue pèse 531 Mo. Pas de chargement depuis un dossier local documenté |

Écarté aussi : [go-sentex](https://github.com/edgetools/go-sentex) (un seul modèle, anglais).

Parmi elles, rembed est la plus crédible : c'est la seule à avoir validé des modèles multilingues.

### La livraison du modèle

Le binaire `llama-server` (13 à 25 Mo compressé) est embarqué dans l'exécutable de Kleia. Le modèle pèse quelques centaines de Mo ; deux façons de le livrer, à trancher :

- **Téléchargé au premier usage depuis Hugging Face**, par Kleia lui-même : révision figée, SHA-256 vérifié, puis `llama-server` tourne avec `--offline`. Hugging Face n'est ici qu'un hébergeur de fichiers, pas un fournisseur de LLM, et le fichier peut aussi être mis en miroir sur nos releases. L'installeur reste léger, mais il faut du réseau une fois.
- **Dans l'installeur** : la recherche marche hors ligne dès le premier lancement, mais l'installeur grossit d'autant.

Pour Granite, il n'y a pas de GGUF officiel : dans les deux cas, c'est nous qui publions le fichier converti.

Il faut enregistrer le `model` et les dimensions avec chaque morceau. Changer de modèle oblige à tout réindexer.

## 3. Place dans l'hexagone

- `ports.Embedder` et `ports.KnowledgeIndex` (indexer / chercher / oublier une source), implémentés par `internal/adapters/sqlite`.
- Un module `knowledge` qui expose l'outil `knowledge.search`. Il passe par le cœur de sécurité comme tous les outils (politique → Command → journal, ADR 0005).
- L'ingestion des fichiers passe par `fsguard` : on n'indexe que les dossiers autorisés.
- **L'utilisateur choisit dans l'interface ce qui est indexé** : une page de réglages où il ajoute et retire des fichiers et des dossiers, voit l'avancement de l'indexation, et choisit l'embedder (local ou fournisseur). Rien n'est indexé sans ce choix. Retirer un élément efface ses morceaux de l'index (voir le droit à l'oubli). Cette page suit les règles habituelles : textes dans les fichiers de langue `en` et `fr`, et page du guide utilisateur mise à jour.
- L'indexation tourne en tâche de fond et reprend où elle s'est arrêtée : le calcul des embeddings est l'étape lente.
- `memory.search` (le module `internal/modules/memory`, encore vide) peut utiliser le même index.

## 4. Trois points de sécurité à ne pas rater

- **Un fournisseur distant reçoit le contenu indexé.** Le mode local est le défaut. Passer à un fournisseur demande un choix explicite de l'utilisateur, avec un avertissement clair.
- **Le contenu récupéré n'est pas fiable.** Les mails et les pages web sont un vecteur d'injection de prompt. Ce contenu doit déclencher le **bandeau de contamination** du design brief, comme une sortie d'outil.
- **Droit à l'oubli.** Effacer une source (un mail supprimé, un dossier retiré des autorisations) doit aussi effacer ses morceaux dans l'index.

## 5. Prochaines étapes

1. **Essai du moteur d'embedding** : convertir Granite en GGUF, le servir avec `llama-server --embeddings` lancé par un petit programme Go, d'abord sur macOS arm64 puis sur les cinq autres cibles. Le binaire est embarqué, extrait puis lancé, comme dans le produit : c'est là qu'on voit si macOS, SmartScreen ou un antivirus le bloquent. Mesurer le temps de démarrage à froid (il fixe le délai d'arrêt après inactivité), le débit d'indexation (morceaux par seconde, donc le temps pour 100k morceaux), la mémoire, et l'écart avec les vecteurs de référence Python. Vérifier au passage le socket UNIX sous Windows et l'usage de Metal.
2. **Essai de qualité** : comparer Granite et Harrier sur un petit corpus FR/EN à nous (questions et passages attendus), en 768 puis en 384 dimensions.
3. **Essai du stockage, deuxième passe** : l'essai sur des vecteurs aléatoires est fait (voir l'annexe). Le rejouer avec de vrais embeddings, variante binaire comprise.
4. **ADR** : sqlite-vec avec modernc, port `Embedder` avec `llama-server` embarqué et lancé à la demande par défaut, fournisseur compatible `/v1/embeddings` en option, fichier d'index séparé. Ajouter une ligne dans `docs/adr/README.md` et une entrée dans la barre latérale `docs/.vitepress/config.mts`.
5. **Épic RAG** dans le backlog (« Kleia – Backlog V0 »), découpé en tickets : port et adaptateur d'embeddings, embarquement et cycle de vie de `llama-server`, adaptateur fournisseur, livraison du modèle, page de réglages (choix des fichiers et de l'embedder), index SQLite hybride, ingestion (notes, mails, fichiers), outil `knowledge.search`, effacement des sources.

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

Le plan retient 768 dimensions (Granite), donc les lignes 768 s'appliquent directement. Réduire à 384 n'a pas été mesuré ; le coût étant linéaire, on attend environ la moitié du temps et de la taille.

\* Des vecteurs aléatoires sont le pire cas pour la quantification binaire. De vrais embeddings ont une structure et donnent un rappel bien meilleur. Il faut mesurer avec de vrais embeddings avant de conclure sur le binaire.

**Lecture :**
- **100k vecteurs : environ 100 à 190 ms par recherche exhaustive.** C'est acceptable pour un appel d'outil, quand le LLM met plusieurs secondes à répondre, mais trop lent pour une recherche à chaque frappe.
- **Le coût est linéaire.** À 1M de morceaux, on passerait à 1 à 2 s. Il faudrait alors réduire le nombre de vecteurs parcourus : filtrer par type de source avant la recherche (partition keys / colonnes de métadonnées de vec0), ou faire un premier tri en binaire puis reclasser.
- **int8 est le bon défaut** : fichier 4 fois plus petit, un peu plus rapide, et rappel de 0,96 à 0,98. Le gain de vitesse reste modeste parce que le C transpilé par modernc n'a pas de SIMD : il va à peu près à la vitesse d'une boucle Go.
- **L'insertion n'est pas le goulot.** Calculer 100k embeddings avec le moteur local, sur CPU, prendra des minutes, voire des heures. L'indexation doit tourner en tâche de fond et pouvoir reprendre où elle s'est arrêtée.
- **Le reclassement via une jointure SQL coûte cher** : il lit un blob par candidat. Si on adopte le binaire, il vaudra mieux reclasser en Go, à partir de vecteurs gardés en mémoire.

Prochaine mesure utile : refaire le test binaire avec de vrais embeddings (le modèle livré avec Kleia) sur un corpus réel.

## Sources

- [modernc.org/sqlite/vec (pkg.go.dev)](https://pkg.go.dev/modernc.org/sqlite@v1.59.0/vec)
- [modernc.org/sqlite Now Supports sqlite-vec (Gorse)](https://gorse.io/posts/sqlite-vec)
- [viant/sqlite-vec](https://pkg.go.dev/github.com/viant/sqlite-vec@v0.1.1)
- [go-again/sqlite](https://github.com/go-again/sqlite)
- [sqlite-vec (asg017)](https://github.com/asg017/sqlite-vec)
- [llama.cpp](https://github.com/ggml-org/llama.cpp) et [son serveur](https://github.com/ggml-org/llama.cpp/blob/master/tools/server/README.md)
- [rembed](https://github.com/rostamlabs/rembed)
- [hugot](https://github.com/knights-analytics/hugot)
- [go-potion](https://github.com/trengrj/go-potion)
- [yzma](https://github.com/hybridgroup/yzma)
- [go-sentex](https://github.com/edgetools/go-sentex)
