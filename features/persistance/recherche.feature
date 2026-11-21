# language: fr
Fonctionnalité: Recherche plein texte dans les conversations

  Contexte:
    Étant donné les conversations suivantes :
      | titre              | message                                          |
      | Préparation comité | Liste les tâches de vendredi                     |
      | Relances           | Envoie le compte-rendu du comité à Claire        |
      | Vacances           | Réserve un hôtel à Lisbonne                      |

  @E6-2
  Scénario: la recherche porte sur les titres et les messages
    Quand l'utilisateur cherche "comite"
    Alors les résultats sont, dans l'ordre : "Préparation comité", "Relances"

  @E6-2
  Scénario: tous les mots de la recherche doivent être présents
    Quand l'utilisateur cherche "claire comité"
    Alors les résultats sont, dans l'ordre : "Relances"

  @E6-2
  Scénario: la recherche est rapide sur un historique volumineux
    Étant donné un historique de 10000 messages
    Quand l'utilisateur cherche "facture altis"
    Alors les résultats arrivent en moins de 200 ms
