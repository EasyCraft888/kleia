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
    Given the backend rejects a call with the code "plugin.exploded"
    When the error is shown in "en"
    Then the message is "Unexpected error (plugin.exploded)."
    And the unknown code is logged

  @E45-7
  Scenario: an outdated toolkit's message links to its settings and to the update guide
    Given the backend rejects a call with the code "settings.toolkit_outdated"
    And the app can open the settings and the user guide
    When the error is shown in "en"
    Then the message is "Your Kleia toolkit is out of date: update it on your server."
    When the user follows "Open Settings › Kleia toolkit"
    Then the settings open at "toolkit"
    When the user follows "How to update the toolkit"
    Then the user guide opens at "toolkit#update-the-toolkit"

  @E45-7
  Scenario: without the app's links, the message stands alone
    Given the backend rejects a call with the code "settings.toolkit_outdated"
    When the error is shown in "en"
    Then the message offers no link
