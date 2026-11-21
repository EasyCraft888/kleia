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
