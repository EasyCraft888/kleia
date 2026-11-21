# language: fr
Fonctionnalité: Suivi des tokens et des coûts
  La consommation de chaque échange avec un modèle est enregistrée avec son
  fournisseur et son modèle ; son coût vient de la grille de prix réglée par
  l'utilisateur.

  Contexte:
    Étant donné la grille de prix suivante, en euros par million de tokens :
      | fournisseur | modèle   | entrée | sortie |
      | anthropic   | claude-* | 3      | 15     |
    Et un fournisseur local "lmstudio" à l'adresse "http://localhost:1234/v1"

  @E6-4
  Scénario: la consommation est enregistrée par fournisseur et modèle
    Quand la conversation "Relances" consomme 1000000 tokens en entrée et 100000 en sortie avec "anthropic" "claude-sonnet-5-5"
    Alors la consommation de "anthropic" est de 1000000 tokens en entrée et 100000 en sortie
    Et la consommation du modèle "anthropic/claude-sonnet-5-5" coûte 4,50 €

  @E6-4
  Scénario: un modèle local ne coûte rien mais ses tokens sont comptés
    Quand la conversation "Relances" consomme 2000000 tokens en entrée et 10000 en sortie avec "lmstudio" "qwen-3-32b"
    Alors la consommation de "lmstudio" est de 2000000 tokens en entrée et 10000 en sortie
    Et la consommation du modèle "lmstudio/qwen-3-32b" coûte 0,00 €

  @E6-4
  Scénario: une alerte signale le dépassement du budget, une fois par mois
    Étant donné un budget mensuel de 5 €
    Quand la conversation "Relances" consomme 1000000 tokens en entrée et 100000 en sortie avec "anthropic" "claude-sonnet-5-5"
    Alors aucune alerte de budget n'est envoyée
    Quand la conversation "Relances" consomme 1000000 tokens en entrée et 100000 en sortie avec "anthropic" "claude-sonnet-5-5"
    Et la conversation "Relances" consomme 1000000 tokens en entrée et 100000 en sortie avec "anthropic" "claude-sonnet-5-5"
    Alors une seule alerte de budget est envoyée
    Et l'alerte ne mentionne que les montants
