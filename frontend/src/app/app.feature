# language: fr
@E5T-9
Fonctionnalité: Démarrage de l'application
  En attendant le shell de l'interface (E7), l'aide occupe la fenêtre.

  Scénario: l'application démarre sur l'aide
    Étant donné que l'application vient de démarrer
    Alors la zone principale est affichée
    Et le sommaire de l'aide est affiché
    Et la page d'accueil du guide est ouverte
