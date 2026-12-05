# Assistant de configuration

Au démarrage, quand Kleia n'a aucun modèle avec qui converser, ou personne
pour transcrire vos enregistrements, lire vos documents ou calculer les
embeddings de la recherche sémantique, l'assistant de configuration s'ouvre
au centre de la fenêtre. Il a deux étapes ; chaque choix qu'il enregistre
est le même que dans les [réglages](configuration.md#l-ecran-des-reglages),
et vous pouvez le changer ensuite.

## Étape 1 : votre modèle de conversation

Les cartes des fournisseurs, comme dans **Réglages › Fournisseurs et
modèles** : enregistrez la clé d'API de votre fournisseur (Anthropic,
OpenAI, OpenRouter), ou l'adresse d'un modèle qui tourne sur cet ordinateur
(LM Studio, Ollama), puis cochez les modèles à proposer. La clé va dans le
trousseau du système, jamais dans le fichier de configuration.

Chaque carte a un bouton **Tester**, qui liste les modèles du fournisseur
(voir [Test de connexion](configuration.md#test-de-connexion-et-suppression-de-la-cle)) ;
une carte sans résultat est testée à son ouverture. **Suivant** est proposé
une fois que le fournisseur de votre modèle par défaut a réussi son test.

**Configurer plus tard** ferme l'assistant sans rien enregistrer d'autre,
qu'un test ait réussi ou non.

## Étape 2 : transcription, documents et recherche sémantique

L'assistant vérifie d'abord que la [boîte à outils Kleia](toolkit.md)
répond à son adresse :

- **elle répond** : elle est choisie pour la transcription, les documents
  et la recherche sémantique ;
- **elle ne répond pas** : rien n'est choisi, et **Lire « Boîte à outils
  auto-hébergée »** ouvre, dans le panneau latéral, la page qui explique
  comment l'installer. Une fois lancée, **Vérifier à nouveau**.

Pour chacune des trois capacités, vous pouvez garder la boîte à outils,
choisir un autre fournisseur déjà configuré (avec son modèle, pour la
transcription et la recherche sémantique), ou **Passer : non configuré**.
Une capacité passée reste désactivée tant que vous ne lui choisissez pas de
fournisseur dans les réglages : joindre un enregistrement ou chercher par
le sens indique alors qu'elle n'est pas configurée.

L'étape propose aussi le **Modèle léger** des petits plus (voir
[Modèle léger](configuration.md#modele-leger)) : quand la boîte à outils en
fournit un et que vous la gardez pour une autre capacité, le modèle léger la
suit et rien de plus n'est enregistré ; sinon, choisissez un fournisseur et
son modèle, ou passez-le.

L'index sémantique lui-même reste sur cet ordinateur ; vous pouvez le
déplacer vers la boîte à outils Kleia dans **Réglages › Recherche sémantique**.

**Terminer** enregistre vos choix. Quand l'un d'eux envoie du contenu vers
un autre ordinateur (un fournisseur en ligne, une boîte à outils sur une
autre machine), une fenêtre liste d'abord ce qui quitte cet ordinateur, avec
les mêmes mots que les réglages ; **Envoyer et terminer** donne votre
accord, **Annuler** n'enregistre rien. Une boîte à outils sur cet
ordinateur ne demande aucun accord.

## L'ouvrir à nouveau

Une fois terminé, ou remis à plus tard, l'assistant ne s'ouvre plus de lui-même, même si
une capacité n'est toujours pas configurée. Pour l'ouvrir à nouveau :
**Réglages › Général › Ouvrir l'assistant de configuration**.

Kleia note dans le fichier de configuration la date à laquelle vous l'avez
parcouru :

```yaml
setup:
  completed_at: "2026-11-26T09:00:00Z"
```

Supprimer ces lignes rouvre l'assistant au démarrage suivant, si quelque
chose n'est toujours pas configuré.
