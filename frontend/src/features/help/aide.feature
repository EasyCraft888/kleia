# language: fr
@E5T-9
Fonctionnalité: Navigation dans l'aide
  Le guide utilisateur est embarqué dans l'application (ADR 0006) : on y
  navigue par le sommaire et par les liens entre pages, sans jamais quitter
  l'application.

  Scénario: ouvrir une page depuis le sommaire
    Étant donné que l'aide est ouverte sur la page d'accueil
    Quand je choisis « Valider les actions » dans le sommaire
    Alors la page « Valider les actions » est affichée
    Et « Valider les actions » est la page courante du sommaire

  Scénario: suivre un lien vers la section d'une autre page
    Étant donné que l'aide est ouverte sur la page d'accueil
    Quand je clique sur le lien « Configuration »
    Alors la page « Configuration » est affichée
    Et la section « Fournisseurs de modèles » est amenée à l'écran
