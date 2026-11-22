# language: en
@E17-15
Feature: Context budget and cost of attachments in the composer
  Before sending, the user knows what the message will weigh. Kleia
  estimates it with the model of the conversation, as the message, its
  attachments, the choices on texts over the budget or the model change:
  each chip shows the tokens of its file, the composer the total of the
  message and, for a priced remote model, its estimated input cost, in the
  metadata style of the usage of an answer. When the message and the
  conversation may not fit in the model's context window, the composer
  warns about it, without blocking the send. The estimate is approximate:
  the usage under each answer keeps the provider's real counts.

  Scenario Outline: a chip shows the estimated tokens of its file, in the active locale
    Given an open conversation in "<locale>"
    And Kleia estimates "photo.png" at 1200 tokens
    When I attach the image "photo.png"
    Then the chip "photo.png" shows "<tokens>"

    Examples:
      | locale | tokens        |
      | en     | ≈ 1,200 tokens |
      | fr     | ≈ 1 200 tokens |

  Scenario: the composer shows the total of the message and its estimated input cost
    Given an open conversation in "en"
    And Kleia estimates "photo.png" at 1200 tokens
    And Kleia estimates the message at 3400 tokens, for an input cost of 0.0102 in "USD"
    When I attach the image "photo.png"
    Then the composer shows "≈ 3,400 tokens · ≈ $0.01"
    And the estimate explains that it is approximate and that its cost is the estimated input cost

  Scenario: a tiny cost shows as below the smallest amount
    Given an open conversation in "fr"
    And Kleia estimates the message at 40 tokens, for an input cost of 0.0001 in "USD"
    When I type "Bonjour"
    Then the composer shows "≈ 40 tokens · < 0,01 $US"

  Scenario: a local model, or one missing from the price grid, shows no cost
    Given an open conversation in "en"
    And Kleia estimates the message at 3400 tokens, without a price
    When I type "Hello"
    Then the composer shows "≈ 3,400 tokens"
    And the composer shows no cost

  Scenario: switching the model asks for a new estimate
    Given an open conversation in "en"
    And Kleia estimates the message at 3400 tokens, without a price
    When I type "Hello"
    Then the composer shows "≈ 3,400 tokens"
    When the conversation switches to the model "openai/gpt-5", for which Kleia estimates the message at 900 tokens
    Then Kleia is asked for a new estimate
    And the composer shows "≈ 900 tokens"

  Scenario: the estimate follows the choice made on a text over the budget
    Given an open conversation in "en"
    And Kleia estimates "server.log" at 120530 tokens, and at 51200 tokens truncated
    When I attach "server.log", a text over the budget
    Then the chip "server.log" shows "≈ 120,530 tokens"
    When I choose "Send truncated: server.log"
    Then Kleia is asked for the estimate of "server.log" truncated
    And the chip "server.log" shows "≈ 51,200 tokens"

  Scenario Outline: a message that may exceed the context window is warned about, and can still be sent
    Given an open conversation in "<locale>"
    And Kleia estimates the message beyond the model's context window
    When I type "<text>"
    Then the composer warns "<warning>"
    And "<send>" is enabled

    Examples:
      | locale | text  | send    | warning                                                         |
      | en     | Hello | Send    | This message may exceed the model's context window              |
      | fr     | Salut | Envoyer | Ce message risque de dépasser la fenêtre de contexte du modèle |

  Scenario: the usage of an answer keeps the provider's real counts
    Given an open conversation in "en" whose answer used 1240 input and 380 output tokens for 0.02 EUR
    And Kleia estimates the message at 3400 tokens, for an input cost of 0.0102 in "EUR"
    When I type "Next question"
    Then the composer shows "≈ 3,400 tokens · ≈ €0.01"
    And the answer still shows "1,240 → 380 tokens · €0.02"
