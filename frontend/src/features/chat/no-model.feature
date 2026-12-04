# language: en
Feature: Without a model, Send is disabled and points to the settings
  With no model configured, nothing can answer: Send stays disabled, and
  the composer says why and links to the provider settings. The message can
  still be written.

  A provider whose last connection test failed is still a configured model:
  Send stays enabled, and the conversation reports the real error of the
  provider.

  @F1-5
  Scenario Outline: with no model configured, Send is disabled and the composer links to the provider settings
    Given no model is configured
    And the app can open the settings
    And an open conversation in "<locale>"
    When I type "<text>"
    Then "<send>" is disabled
    And "<send>" is explained by "<hint>"
    And the composer offers "<link>"

    Examples:
      | locale | text              | send    | hint                                                                    | link                                      |
      | en     | Summarise my week | Send    | No model is configured. Add a provider in the settings.                 | Open Settings › Providers and models      |
      | fr     | Résume ma semaine | Envoyer | Aucun modèle n'est configuré. Ajoutez un fournisseur dans les réglages. | Ouvrir Réglages › Fournisseurs et modèles |

  @F1-5
  Scenario: with no model configured, Enter sends nothing
    Given no model is configured
    And an open conversation in "en"
    And I type "Summarise my week"
    When I press Enter
    Then nothing is sent

  @F1-5
  Scenario: the composer's link opens the provider settings
    Given no model is configured
    And the app can open the settings
    And an open conversation in "en"
    When I follow "Open Settings › Providers and models"
    Then the settings open at "providers"

  @F1-5
  Scenario: a provider whose connection test failed still lets the user send, and the conversation reports its error
    Given the conversation's model is "anthropic/claude-sonnet-4-5", whose provider failed its last connection test
    And an open conversation in "en"
    When I send "Summarise my week"
    And the agent stops with the error code "model.unauthorized" and the params "provider=anthropic"
    Then the message "Anthropic refused the API key, or no key is saved." is shown in the conversation
    And the composer does not say "No model is configured. Add a provider in the settings."
