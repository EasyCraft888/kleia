# Gabarit d'un ticket de test QA

Titre : `QA · <nom de la Feature, tel qu'écrit dans le .feature>`

Le corps suit **exactement** ce gabarit. La première ligne est le marqueur,
sans rien devant — `qa-board.sh` refuse un corps qui ne commence pas par lui.
Les libellés d'interface sont cités **à la lettre** depuis les fichiers de
traduction de la feature, dans la langue où se fait le run ; l'autre langue
suit entre parenthèses quand elle aide à retrouver le texte dans le code.

````markdown
<!-- qa-feature path=<chemin du .feature depuis la racine> sha=<sha complet du commit cible> -->
> Ticket généré par `/qa-tickets` depuis [`<nom>.feature`](https://github.com/<.repo>/blob/<sha>/<chemin>) @ `<sha court>`.
> Ne pas éditer à la main : le prochain passage réécrit ce corps. Les résultats d'exécution vivent dans les commentaires.

## Contexte
<la description libre de la Feature, traduite en français, 2 à 5 lignes>

## Préconditions
- **Compte** : <utilisateur connecté, rôle requis le cas échéant> | aucun
- **Données** : <ce qu'il faut créer avant, et comment — ex. « une note créée
  depuis l'écran Notes », « un fichier importé depuis `<chemin d'exemple versionné>`
  via Importer »> | aucune
- **État du navigateur** : <ex. « aucun thème mémorisé (`localStorage` vidé pour
  l'origine) »> | aucun
- **Point de départ** : `<route>` — <écran>

## Scénarios

### S1 · <nom du scénario, verbatim>
**Navigateur** : oui
**Étapes**
1. <action concrète : ouvrir `/…`, cliquer « <libellé exact> », saisir « … » dans le champ « … »>
2. …

**Critères d'acceptation**
- [ ] <un observable par `Then` / `And` : ce que l'écran montre, libellé exact>
- [ ] …

### S2 · <nom>
**Navigateur** : non — <raison : la panne est injectée par un faux de l'API
(`<step>`), impossible à reproduire contre l'API réelle sans la modifier>
**Couvert par** : `<chemin du spec qui exécute le .feature>` (DOM simulé)

## Hors navigateur
<liste des scénarios `Navigateur : non`, un par ligne avec la raison> | aucun
````

## Règles d'écriture

- **Un critère = un `Then`/`And`.** Jamais de critère qui n'est pas dans le
  `.feature` ; si le spec vérifie plus que le Gherkin, on s'en tient au Gherkin.
- **Les étapes sont des gestes**, pas des intentions : « cliquer « Supprimer »
  puis « Confirmer » dans la fenêtre », pas « supprimer la note ». Les
  gestes se lisent dans le spec (`userEvent.click(getByRole('button', { name }))`)
  et le `support/` de la feature.
- **Un `Background`** se recopie en tête des étapes de chaque scénario — le
  testeur exécute un scénario isolé.
- **`Navigateur : non`** quand le scénario demande :
  - une réponse d'API forcée par un faux (refus, erreur 500, réseau coupé) ;
  - une préférence système simulée (`matchMedia`) que le navigateur réel ne
    peut pas basculer à la volée — sauf si le testeur peut la régler (les
    DevTools « Rendering » ne sont pas pilotables : `non`) ;
  - une boîte native (`beforeunload` sur rechargement ou fermeture d'onglet) ;
  - un courrier ou une notification réellement reçus.
  Une valeur de `localStorage` illisible, elle, se prépare via
  `javascript_tool` : `oui`, en le disant dans les préconditions.
- **Données préfixées** : tout identifiant (slug) créé par une étape s'écrit
  `qa-<slug-court>` ; `qa-run` le complètera du numéro d'issue.
