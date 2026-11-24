# language: en
@E7-11
Feature: Costs screen
  For a month, the costs screen shows the usage recorded in the ledger: one
  row per conversation with its models, the cost of every day, the total per
  provider, the month total and, on the current month only, the budget
  state. The backend aggregates; it sends numbers and a currency, never
  formatted text. A month is written "YYYY-MM"; no month means the current
  one.

  Background:
    Given today is 2026-11-21
    And the price grid, in EUR per million tokens:
      | provider   | model         | input | output |
      | anthropic  | claude-*      | 1     | 1      |
      | openrouter | openai/gpt-5* | 2     | 2      |
    And the conversations "Follow-ups" and "Invoices" exist
    And the following usage was recorded:
      | day        | conversation | provider   | model             | input   | output  |
      | 2026-10-31 | Invoices     | anthropic  | claude-haiku-5    | 9000000 | 0       |
      | 2026-11-03 | Follow-ups   | anthropic  | claude-sonnet-5-5 | 3000000 | 1000000 |
      | 2026-11-12 | Follow-ups   | openrouter | openai/gpt-5.1    | 500000  | 500000  |
      | 2026-11-21 | Invoices     | anthropic  | claude-haiku-5    | 1000000 | 0       |
      | 2026-11-21 | Follow-ups   | anthropic  | claude-sonnet-5-5 | 1000000 | 0       |

  Scenario: one row per conversation with its top-cost model and the other models
    Given a monthly budget of 20.00 EUR
    When the user opens the costs screen
    Then the costs screen shows the month "2026-11" in "EUR"
    And the costs screen lists the conversations:
      | conversation | models                                                     | tokens  | cost | unpriced |
      | Follow-ups   | claude-sonnet-5-5 (anthropic), openai/gpt-5.1 (openrouter) | 6000000 | 7.00 | 0        |
      | Invoices     | claude-haiku-5 (anthropic)                                 | 1000000 | 1.00 | 0        |

  Scenario: the month total is the sum of the rows, split by provider
    When the user opens the costs screen
    Then the month total is 7000000 tokens for 8.00 EUR
    And the month total is the sum of the conversation rows
    And the provider totals are:
      | provider   | tokens  | cost | unpriced |
      | anthropic  | 6000000 | 6.00 | 0        |
      | openrouter | 1000000 | 2.00 | 0        |

  Scenario: usage with an unknown cost is counted on every aggregate
    Given the following usage was recorded:
      | day        | conversation | provider   | model                   | input  | output |
      | 2026-11-21 | Invoices     | openrouter | mistralai/mistral-large | 200000 | 0      |
    When the user opens the costs screen
    Then the costs screen lists the conversations:
      | conversation | models                                                       | tokens  | cost | unpriced |
      | Follow-ups   | claude-sonnet-5-5 (anthropic), openai/gpt-5.1 (openrouter)   | 6000000 | 7.00 | 0        |
      | Invoices     | claude-haiku-5 (anthropic), mistralai/mistral-large (openrouter) | 1200000 | 1.00 | 1        |
    And the month total is 7200000 tokens for 8.00 EUR, 1 usage with an unknown cost excluded
    And the provider totals are:
      | provider   | tokens  | cost | unpriced |
      | anthropic  | 6000000 | 6.00 | 0        |
      | openrouter | 1200000 | 2.00 | 1        |
    And the day 2026-11-21 costs 2.00 EUR, 1 usage with an unknown cost excluded

  Scenario Outline: the budget state is shown on the current month
    Given a monthly budget of <limit> EUR
    When the user opens the costs screen
    Then the budget is "<state>" with 8.00 EUR spent of <limit> EUR

    Examples:
      | limit | state    |
      | 20.00 | ok       |
      | 10.00 | warning  |
      | 8.00  | exceeded |

  Scenario: without a budget, the costs are in US dollars, the providers' currency
    When the user opens the costs screen
    Then the costs screen shows the month "2026-11" in "USD"

  Scenario: a past month carries no budget state
    Given a monthly budget of 10.00 EUR
    When the user opens the costs screen for "2026-10"
    Then the costs screen shows the month "2026-10" in "EUR"
    And the month total is 9000000 tokens for 9.00 EUR
    And the costs screen carries no budget

  Scenario: every day of the month has a bar, today included
    When the user opens the costs screen
    Then the costs screen has the 30 days from 2026-11-01 to 2026-11-30
    And the costs screen marks 2026-11-21 as today
    And the day 2026-11-01 costs 0.00 EUR
    And the day 2026-11-03 costs 4.00 EUR
    And the day 2026-11-12 costs 2.00 EUR
    And the day 2026-11-21 costs 2.00 EUR

  Scenario: usage of a conversation that no longer exists is shown as deleted
    Given the following usage was recorded:
      | day        | conversation | provider  | model          | input  | output |
      | 2026-11-05 | Old draft    | anthropic | claude-haiku-5 | 500000 | 0      |
    When the user opens the costs screen
    Then the conversation "Old draft" is listed as deleted, without a title, for 500000 tokens and 0.50 EUR
    And the month total is the sum of the conversation rows

  Scenario: a malformed month is refused with a code
    When the user opens the costs screen for "November"
    Then the costs screen refuses it with the error code "costs.invalid_month" and the parameter "month" = "November"
