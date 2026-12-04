# language: en
@E7-12
Feature: Error messages from backend codes
  The backend sends an error code with its parameters; the interface shows
  the matching locale text.

  Scenario Outline: a known code is shown in the active locale
    Given the backend rejects a call with the code "agent.turn_limit" and "max" = "3"
    When the error is shown in "<locale>"
    Then the message is "<message>"

    Examples:
      | locale | message                                                         |
      | en     | The assistant stopped after 3 steps without a final answer.     |
      | fr     | L'assistant s'est arrêté après 3 étapes sans réponse finale.    |

  Scenario: an unknown code shows a generic message and is logged
    Given the backend rejects a call with the code "module.exploded"
    When the error is shown in "en"
    Then the message is "Unexpected error (module.exploded)."
    And the unknown code is logged

  @E45-7
  Scenario: an outdated toolkit's message links to its settings and to the update guide
    Given the backend rejects a call with the code "settings.toolkit_outdated"
    And the app can open the settings and the user guide
    When the error is shown in "en"
    Then the message is "Your Kleia toolkit is out of date: update it."
    When the user follows "Open Settings › Kleia toolkit"
    Then the settings open at "toolkit"
    When the user follows "How to update the toolkit"
    Then the user guide opens at "toolkit#update-the-toolkit"

  @E45-7
  Scenario: without the app's links, the message stands alone
    Given the backend rejects a call with the code "settings.toolkit_outdated"
    When the error is shown in "en"
    Then the message offers no link

  @F1-5
  Scenario: with no model configured, the message links to the provider settings
    Given the backend rejects a call with the code "model.not_configured"
    And the app can open the settings and the user guide
    And the error is shown in "en"
    When the user follows "Open Settings › Providers and models"
    Then the message is "No model is configured. Add a provider in the settings."
    And the settings open at "providers"
    And the message offers no link to the user guide
