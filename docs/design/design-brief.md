# Design Brief – Assistant de bureau

Brief à fournir à Claude Design pour concevoir l'interface de l'assistant de bureau (application Wails, React en TypeScript strict).

## Contexte

Application de bureau jouant le rôle d'assistante de direction : chat avec un agent IA qui gère tâches, notes, fichiers, emails et recherche web, extensible par plugins. Elle se connecte à des modèles distants (Claude, OpenRouter) ou locaux (LM Studio). Utilisateur cible : professionnel exigeant, usage quotidien et prolongé.

## Principes de design

- **Sobre et dense** : outil de travail, pas une vitrine. Lisible pendant des heures.
- **Confiance visible** : l'utilisateur sait toujours ce que l'agent va faire, avec quel modèle, et si une action attend sa validation.
- **Contrôle humain** : toute action sensible passe par une validation claire, jamais ambiguë.
- **Cohérence** : modules et plugins partagent un même langage visuel.
- Thèmes clair et sombre, accessibilité (contrastes, navigation clavier complète).

## Stack visuelle

- **Tailwind CSS** pour le style.
- **shadcn/ui** pour les composants : basés sur Radix (accessibilité, navigation clavier), copiés dans `shared/ui` du dépôt, donc entièrement personnalisables.
- **Design tokens** en variables CSS (couleurs, rayons, espacements), consommés par Tailwind : les thèmes clair et sombre ne changent que les variables.
- **Icônes** : Lucide, cohérent avec shadcn/ui.
- Les maquettes doivent rester réalisables avec ces composants : privilégier les composants shadcn/ui existants (Dialog, Sheet, Command, Tabs, Toast…) plutôt que des composants sur mesure.

## Direction visuelle

Base neutre et sobre dans l'esprit de Linear ou Raycast, avec une touche de chaleur pour que l'assistante ne paraisse pas froide.

- **Couleurs** : gris légèrement chauds (famille stone de Tailwind) ; une seule couleur d'accent, ambre ou orange doux, réservée aux actions principales.
- **Couleurs sémantiques, jamais décoratives** : ambre pour la validation en attente et le bandeau de contamination ; rouge pour les actions destructrices ; vert pour les succès.
- **Typographie** : Inter pour l'interface ; JetBrains Mono pour le code et les appels d'outils.
- **Densité** : espacements compacts, coins légèrement arrondis, peu d'ombres, bordures fines ; le contenu prime sur le décor.
- **Thème sombre soigné en priorité**, à égalité avec le clair, contrastes conformes WCAG AA.

## Structure générale

- **Barre latérale gauche** : liste des conversations (recherche, épinglage), accès aux modules (Tâches, Notes, Emails, Fichiers), plugins installés, réglages.
- **Zone centrale** : conversation en cours.
- **Panneau droit repliable** : vue dédiée du module actif (ex. la to-do list ouverte à côté du chat).
- **En-tête de conversation** : titre, sélecteur de modèle avec indicateur local / distant, consommation de tokens de la conversation.
- Icône dans la barre système avec accès rapide et indicateur de validations en attente.

## Écrans et composants

### 1. Chat

- Messages utilisateur et assistant, texte affiché au fil de l'eau.
- Appels d'outils affichés en blocs compacts et dépliables : nom de l'outil, statut (en cours, réussi, refusé, erreur), durée.
- Résultats des modules rendus avec leur vue dédiée directement dans le fil.
- Bouton d'annulation visible pendant que l'agent travaille.

### 2. Bandeau de contamination

Affiché en haut d'une conversation dès qu'elle contient du contenu externe : « Cette conversation contient du contenu extérieur : toutes les actions demanderont une validation humaine. » Visible mais non alarmiste, persistant.

### 3. Fenêtre de validation

Composant central du produit.

- Ce qui va être fait, en langage clair, avec l'outil concerné.
- Chaîne d'appel lisible (ex. « Le plugin Docker veut envoyer cet email »).
- Raison de la demande : configuration ou conversation contaminée.
- Vue dédiée éditable quand elle existe (brouillon d'email, liste de fichiers à supprimer).
- Actions : Approuver, Refuser avec note optionnelle pour le modèle, portée « une fois » ou « pour cette session » (seulement « une fois » si contaminée).
- Badge « local, non relu » ou « auteur inconnu » pour les plugins concernés.

### 4. Vues des modules

- **Tâches** : liste avec cases à cocher, échéances, priorité, ajout rapide.
- **Notes** : liste et éditeur Markdown.
- **Emails** : boîte de réception, lecture d'un email, brouillon éditable (destinataires, objet, corps) avec bouton Envoyer.
- **Fichiers** : résultats de recherche, aperçu, confirmation de suppression listant les fichiers.
- **Recherche web** : résultats avec sources.

### 5. Centre de notifications

Liste des notifications (validation en attente, tâche planifiée terminée, plugin en échec, alerte de budget), clic vers la conversation ou la vue concernée.

### 6. Réglages

- Fournisseurs et modèles, clés API (saisie masquée, stockage dans le coffre-fort du système).
- Permissions par outil ou par motif : automatique, à confirmer, interdit. Écran clair, sans ambiguïté.
- Dossiers autorisés, notifications, budget.
- Écrans de réglages des modules et plugins générés depuis leur manifeste : prévoir un système de formulaires générique.
- Écran de confirmation des modifications externes de la configuration (différences affichées).

### 7. Catalogue de plugins

Recherche, fiche détaillée (description, auteur, version, permissions demandées), installation avec écran d'acceptation des permissions, mises à jour, gestion des auteurs de confiance.

### 8. Éditeur de plugins

Éditeur de code, formulaire du manifeste, console de test (appels d'outils, appels à l'hôte, permissions), statut de compilation, bouton Soumettre.

### 9. Suivi des coûts

Consommation et coûts par conversation, jour, mois et fournisseur.

## Livrables attendus

- Maquettes des écrans 1 à 9, thèmes clair et sombre.
- Bibliothèque de composants : messages, blocs d'outils, fenêtre de validation, badges de confiance, bandeau, formulaires.
- Priorité : chat, fenêtre de validation et vues des modules Tâches et Emails.
