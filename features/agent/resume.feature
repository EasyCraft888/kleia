# language: fr
Fonctionnalité: Résumé des longues conversations
  Au-delà d'un seuil de la fenêtre de contexte du modèle, les messages les
  plus anciens sont résumés par le modèle ; les messages récents lui sont
  transmis entiers. L'historique complet reste conservé pour l'affichage, et
  l'état contaminé survit au résumé.

  Contexte:
    Étant donné le modèle a une fenêtre de contexte de 1000 tokens
    Et le modèle résume les anciens messages par "Résumé des échanges précédents."
    Et le modèle répond successivement :
      | tour | réponse                |
      | 1    | texte "Voici la suite." |

  @E3-7
  Scénario: au-delà du seuil, les anciens messages sont résumés et les récents restent entiers
    Étant donné la conversation compte déjà 10 échanges de 60 mots
    Quand l'utilisateur envoie "Et maintenant ?"
    Alors les messages plus anciens sont confiés au résumé, à partir de "Ancienne demande n°1 "
    Et le modèle reçoit d'abord le résumé "Résumé des échanges précédents."
    Et les messages récents lui sont transmis entiers, à partir de "Ancienne demande n°9 "
    Et l'assistante répond "Voici la suite."
    Et l'historique complet reste conservé

  @E3-7
  Scénario: en deçà du seuil, la conversation est transmise entière
    Étant donné la conversation compte déjà 2 échanges de 60 mots
    Quand l'utilisateur envoie "Et maintenant ?"
    Alors aucun résumé n'est produit
    Et l'assistante répond "Voici la suite."

  @E3-7
  Scénario: le résumé d'une conversation contaminée reste du contenu externe
    Étant donné la conversation est contaminée
    Et la conversation compte déjà 10 échanges de 60 mots
    Quand l'utilisateur envoie "Et maintenant ?"
    Alors le modèle reçoit d'abord le résumé "Résumé des échanges précédents."
    Et la conversation est marquée contaminée
    Et le résumé et la transcription résumée sont traités comme contenu externe
