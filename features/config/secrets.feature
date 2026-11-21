# language: fr
Fonctionnalité: Secrets
  Les clés d'API et mots de passe sont rangés dans le coffre-fort du système
  (Trousseau macOS, Gestionnaire d'identification Windows, Secret Service
  sous Linux). Une variable d'environnement prend le relais quand le
  coffre-fort ne contient pas le secret ou n'est pas disponible. Le fichier
  de configuration ne contient que des références, et aucun message, donc
  aucun journal, ne reproduit une clé.

  @E5-2
  Scénario: la variable d'environnement de Kleia prend le relais du coffre-fort
    Étant donné un coffre-fort du système simulé et vide
    Et la variable d'environnement "KLEIA_SECRET_EMAIL_PERSO" vaut "mot-de-passe-de-test"
    Quand l'application lit le secret "email/perso"
    Alors elle obtient la valeur "mot-de-passe-de-test"

  @E5-2
  Scénario: la variable usuelle du fournisseur prend le relais du coffre-fort
    Étant donné un coffre-fort du système simulé et vide
    Et la variable d'environnement "ANTHROPIC_API_KEY" vaut "cle-depuis-l-environnement"
    Quand l'application lit le secret "provider/anthropic"
    Alors elle obtient la valeur "cle-depuis-l-environnement"

  @E5-2
  Scénario: le coffre-fort a priorité sur l'environnement
    Étant donné un coffre-fort du système simulé et vide
    Et le secret "provider/anthropic" est rangé dans le coffre-fort avec la valeur "cle-du-coffre"
    Et la variable d'environnement "ANTHROPIC_API_KEY" vaut "cle-depuis-l-environnement"
    Quand l'application lit le secret "provider/anthropic"
    Alors elle obtient la valeur "cle-du-coffre"

  @E5-2
  Scénario: un coffre-fort indisponible n'empêche pas d'utiliser l'environnement
    Étant donné un coffre-fort du système indisponible
    Et la variable d'environnement "KLEIA_SECRET_PROVIDER_ANTHROPIC" vaut "cle-depuis-l-environnement"
    Quand l'application lit le secret "provider/anthropic"
    Alors elle obtient la valeur "cle-depuis-l-environnement"

  @E5-2
  Scénario: un secret introuvable indique la variable à définir
    Étant donné un coffre-fort du système indisponible
    Quand l'application lit le secret "email/perso"
    Alors le secret est introuvable
    Et le message mentionne "KLEIA_SECRET_EMAIL_PERSO"

  @E5-2
  Scénario: le fichier de configuration ne contient que la référence de la clé
    Étant donné un coffre-fort du système simulé et vide
    Et le secret "provider/anthropic" est rangé dans le coffre-fort avec la valeur "sk-ant-api03-CLE-DE-TEST-0123456789"
    Quand l'application enregistre un fournisseur "anthropic" dont la clé est "provider/anthropic"
    Alors le fichier de configuration contient "provider/anthropic"
    Et le fichier de configuration ne contient pas "sk-ant-api03-CLE-DE-TEST-0123456789"

  @E5-2
  Scénario: l'application refuse d'écrire une clé en clair dans le fichier
    Quand l'application enregistre un fournisseur "anthropic" dont la clé est "sk-ant-api03-CLE-DE-TEST-0123456789"
    Alors l'enregistrement est refusé
    Et le message mentionne "coffre-fort"
    Et le message ne contient pas "CLE-DE-TEST"
    Et le fichier de configuration ne contient pas "sk-ant-api03-CLE-DE-TEST-0123456789"

  @E5-2
  Scénario: une clé collée en clair dans le fichier est refusée sans être recopiée
    Étant donné un fichier de configuration contenant :
      """yaml
      version: 1
      providers:
        - id: anthropic
          kind: anthropic
          api_key: sk-ant-api03-CLE-DE-TEST-0123456789
      """
    Quand l'application charge la configuration
    Alors le chargement signale une configuration invalide qui mentionne "clé d'API est écrite en clair"
    Et le message ne contient pas "CLE-DE-TEST"
    Et l'application démarre en mode sûr

  @E5-2
  Scénario: une erreur du coffre-fort ne reproduit jamais la clé
    Étant donné un coffre-fort du système défaillant qui recopie "sk-ant-api03-CLE-DE-TEST-0123456789" dans ses erreurs
    Quand l'application enregistre le secret "provider/anthropic" avec la valeur "sk-ant-api03-CLE-DE-TEST-0123456789"
    Alors l'enregistrement échoue
    Et le message mentionne "provider/anthropic"
    Et le message ne contient pas "CLE-DE-TEST"

  # Utilise le vrai coffre-fort, absent en CI : à jouer à la main avec
  # go test ./internal/acceptance/ -godog.tags=@coffre-systeme
  @E5-2 @coffre-systeme
  Scénario: aller-retour dans le coffre-fort réel du système
    Étant donné le coffre-fort réel du système
    Quand l'application enregistre le secret "kleia-acceptance/aller-retour" avec la valeur "valeur-de-test"
    Et l'application lit le secret "kleia-acceptance/aller-retour"
    Alors elle obtient la valeur "valeur-de-test"
    Quand l'application supprime le secret "kleia-acceptance/aller-retour"
    Et l'application lit le secret "kleia-acceptance/aller-retour"
    Alors le secret est introuvable
