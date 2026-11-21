# language: fr
Fonctionnalité: Journal des actions
  Chaque appel d'outil est tracé dans le journal. Le contenu complet n'est
  conservé qu'en mode débogage, et pour une durée limitée.

  @E6-3
  Scénario: par défaut, seules les métadonnées sont enregistrées
    Étant donné un journal hors mode débogage
    Quand l'envoi d'un email à "claire@exemple.fr" est journalisé avec son contenu complet
    Alors le journal contient l'outil, la décision, l'issue et la chaîne d'appel
    Et le journal ne contient pas le contenu complet

  @E6-3
  Scénario: en mode débogage, le contenu complet est enregistré
    Étant donné un journal en mode débogage
    Quand l'envoi d'un email à "claire@exemple.fr" est journalisé avec son contenu complet
    Alors le journal contient le contenu complet

  @E6-3
  Scénario: les entrées trop anciennes sont purgées automatiquement
    Étant donné un journal conservé 30 jours
    Et une action journalisée il y a 31 jours
    Et une action journalisée il y a 2 jours
    Quand une nouvelle action est journalisée
    Alors le journal contient 2 entrées
