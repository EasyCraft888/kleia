# Mode incognito

Le mode incognito vous permet de travailler sans laisser de traces sur cet
ordinateur. Il est désactivé à chaque démarrage de Kleia : il n'est jamais
mémorisé d'un lancement à l'autre.

## L'activer ou le désactiver

Dans l'en-tête de la conversation, cliquez sur le bouton **Mode incognito**
(l'icône de fantôme). Tant que le mode est activé, le bouton est enfoncé, la
fenêtre prend une teinte violette et une barre en haut de la fenêtre indique
**Incognito activé** et liste les interrupteurs en vigueur. La barre est
affichée sur tous les écrans, réglages compris. Un lecteur d'écran annonce le
changement.

Activer ou désactiver l'incognito **démarre toujours une nouvelle
conversation**. La conversation dans laquelle vous étiez n'est pas modifiée, et
une conversation incognito est supprimée à la fin du mode : rien n'en est
conservé. Une conversation incognito n'est jamais dans un
[projet](projects.md#les-conversations-d-un-projet).

## Les trois interrupteurs

Dans **Réglages › Incognito**, trois interrupteurs indiquent ce que l'incognito
désactive :

- **Journal d'audit** : les appels d'outils ne sont pas inscrits dans le
  journal d'audit.
- **Historique** : la conversation reste en mémoire uniquement. Elle n'est
  jamais listée, recherchée ni enregistrée, et elle est perdue à la fin de
  l'incognito.
- **Journaux** : rien n'est écrit dans le journal de l'application.

Quels que soient les interrupteurs, une conversation incognito n'est jamais
indexée pour la [recherche sémantique](semantic-search.md) : même conservée
avec l'interrupteur **Historique** désactivé, elle n'est jamais retrouvée par
le sens.

Les trois sont activés par défaut. Une modification est enregistrée
immédiatement, mais elle ne s'applique qu'à la prochaine activation de
l'incognito : les interrupteurs en vigueur sont ceux que le mode avait quand
vous l'avez activé, et la barre affiche exactement ceux-là.

## Ce qui continue de se produire

L'incognito arrête l'enregistrement, pas les vérifications :

- les permissions, les contrôles d'arguments, les validations et les délais
  s'appliquent exactement comme d'habitude : Kleia vous demande toujours votre
  accord avant une action qui en a besoin ;
- l'assistante peut toujours chercher dans sa [mémoire](memory.md), mais
  **aucun souvenir n'est enregistré** : elle est prévenue qu'elle ne peut rien
  retenir pendant une conversation incognito, même gardée dans votre
  historique et rouverte une fois l'incognito désactivé, et rien n'arrive dans la liste
  des souvenirs ni dans la recherche sémantique ;
- les coûts sont toujours comptabilisés, donc votre budget mensuel continue de
  fonctionner, mais sans la conversation à laquelle ils appartiennent : ils
  apparaissent sur une ligne anonyme « Navigation privée » ;
- avec un fournisseur distant, vos messages sont toujours envoyés à ce
  fournisseur, comme dans n'importe quelle conversation.

## Ce qui est perdu

Avec les interrupteurs activés, une conversation incognito est introuvable par
la suite, et le journal ne peut plus dire ce que Kleia a exécuté pendant
celle-ci. Désactivez un interrupteur si vous préférez conserver cette couche,
avant d'activer l'incognito.
