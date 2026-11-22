# language: en
@E7-11
Feature: Costs
  The costs panel shows, for a month, its total, the budget state, a daily
  histogram, the totals per provider and one row per conversation. Every
  figure comes from the backend; amounts, numbers and dates are formatted for
  the active locale, in the budget's currency. The current month is the
  backend's, never the interface clock's.

  Background:
    Given the backend says today is 2026-11-21 and the currency is EUR
    And the monthly budget of 50.00 EUR is "ok" with 16.00 EUR spent
    And November 2026 cost 16.00 EUR: Anthropic 10.00 EUR, OpenRouter 6.00 EUR
    And these conversations used November 2026:
      | conversation | models                                        | tokens | cost  |
      | Follow-ups   | anthropic claude-sonnet-5-5, openrouter openai/gpt-5.1 | 850    | 12.70 |
      | Invoices     | anthropic claude-haiku-5                      | 420    | 3.30  |
    And October 2026 has no usage

  Scenario: the current month shows its total, its providers and one row per conversation
    When I open the costs in "en"
    Then the costs show "November 2026" with the total "€16.00"
    And the provider "Anthropic" totals "€10.00" and the provider "OpenRouter" totals "€6.00"
    And the conversation rows read, in this order:
      | conversation | model                         | others | tokens | cost   |
      | Follow-ups   | claude-sonnet-5-5 · Anthropic | +1     | 850    | €12.70 |
      | Invoices     | claude-haiku-5 · Anthropic    |        | 420    | €3.30  |
    And no budget banner is shown
    And "Next month" is disabled

  Scenario: the histogram marks the current day
    When I open the costs in "en"
    Then the histogram "Daily costs" has a bar for each of the 30 days
    And the bar "November 21" is marked as the current day

  Scenario Outline: the budget banner on the current month
    Given the monthly budget of <limit> EUR is "<state>" with 16.00 EUR spent
    When I open the costs in "<locale>"
    Then the budget banner reads "<banner>"

    Examples:
      | locale | state    | limit | banner                                                |
      | en     | warning  | 20.00 | 80% of the monthly budget reached — €16.00 of €20.00  |
      | fr     | warning  | 20.00 | 80 % du budget mensuel atteint — 16,00 € sur 20,00 €  |
      | en     | exceeded | 15.00 | Monthly budget exceeded — €16.00 of €15.00            |

  Scenario: a past month without usage
    Given the monthly budget of 20.00 EUR is "warning" with 16.00 EUR spent
    When I open the costs in "en"
    And I go to "Previous month"
    Then the backend is asked for the month "2026-10"
    And the costs show "October 2026" and "No usage this month"
    And no budget banner is shown
    And "Next month" is enabled

  Scenario: a conversation that no longer exists, and usage with an unknown cost
    Given a conversation that no longer exists used 120 tokens of "anthropic claude-haiku-5" for 0.50 EUR
    And the conversation "Drafts" used 300 tokens of "openrouter mistralai/mistral-large" at an unknown cost
    When I open the costs in "en"
    Then the row "Deleted conversation" reads "claude-haiku-5 · Anthropic", "120" and "€0.50"
    And the row "Drafts" reads "mistralai/mistral-large · OpenRouter", "300" and "cost unknown"
    And the month total reads "excludes usage with unknown cost (1)"

  Scenario: the costs follow the locale
    When I open the costs in "fr"
    Then the costs show "novembre 2026" with the total "16,00 €"
    And the provider "Anthropic" totals "10,00 €" and the provider "OpenRouter" totals "6,00 €"
    And "Mois suivant" is disabled

  # E15-5: usage recorded while incognito was on has no conversation. The
  # backend sends it as one conversation line flagged "incognito", with no id
  # and no title, after counting it in every other total.
  @E15-5
  Scenario: incognito usage is counted in the totals and shown as one line without title or link
    Given incognito usage of 1.50 EUR used 500 tokens of "anthropic claude-sonnet-5-5" this month
    When I open the costs in "en"
    Then the costs show "November 2026" with the total "€17.50"
    And the provider "Anthropic" totals "€11.50" and the provider "OpenRouter" totals "€6.00"
    And the conversation rows read, in this order:
      | conversation | model                         | others | tokens | cost   |
      | Follow-ups   | claude-sonnet-5-5 · Anthropic | +1     | 850    | €12.70 |
      | Invoices     | claude-haiku-5 · Anthropic    |        | 420    | €3.30  |
      | Incognito    | claude-sonnet-5-5 · Anthropic |        | 500    | €1.50  |
    And the "Incognito" row shows no title, is not a link and is not marked as deleted

  @E15-5
  Scenario: the incognito line follows the locale
    Given incognito usage of 1.50 EUR used 500 tokens of "anthropic claude-sonnet-5-5" this month
    When I open the costs in "fr"
    Then the row "Navigation privée" reads "claude-sonnet-5-5 · Anthropic", "500" and "1,50 €"
    And the "Navigation privée" row shows no title, is not a link and is not marked as deleted
