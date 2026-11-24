# language: en
@E7-14
Feature: Pricing a model call
  The cost of a model call comes from the first source that has it: zero
  for a local model, the amount the provider reports it charged
  (OpenRouter), the user's price grid, then the built-in list prices of the
  provider's own API (Anthropic, OpenAI). The reported amounts and the
  built-in prices are in US dollars, the default currency: with a budget in
  another currency, only the user's grid prices a call. The input tokens
  read from or written to the prompt cache are billed at their own rates.

  Scenario: a Claude model without a price grid is priced at the list price
    Given the provider "anthropic" of kind "anthropic" at "" offers "claude-sonnet-5-5"
    And the model answers using 1000000 input and 100000 output tokens
    When the user sends a message
    Then the answer costs 3.00
    And the month's spending is 3.00

  Scenario: a dated snapshot is priced as its model
    Given the provider "anthropic" of kind "anthropic" at "" offers "claude-sonnet-4-5-20250929"
    And the model answers using 1000000 input and 0 output tokens
    When the user sends a message
    Then the answer costs 3.00

  Scenario: an unlisted variant keeps an unknown cost rather than a guessed one
    Given the provider "anthropic" of kind "anthropic" at "" offers "claude-sonnet-5-5-preview"
    And the model answers using 1000000 input and 100000 output tokens
    When the user sends a message
    Then the answer's cost is unknown

  Scenario: the input tokens read from and written to the cache have their own rates
    Given the provider "anthropic" of kind "anthropic" at "" offers "claude-opus-5-5"
    And the model answers using 1000000 input tokens, 800000 of them read from the cache and 100000 written to it, and 0 output tokens
    When the user sends a message
    Then the answer costs 1.06

  Scenario: a long prompt on Claude Haiku 5.5 is billed at the long-context rate
    Given the provider "anthropic" of kind "anthropic" at "" offers "claude-haiku-5-5"
    And the model answers using 200000 input and 0 output tokens
    When the user sends a message
    Then the answer costs 0.10

  Scenario: an OpenAI model without a price grid is priced at the list price
    Given the provider "openai" of kind "openai" at "https://api.openai.com/v1" offers "gpt-5.4-mini"
    And the model answers using 1000000 input tokens, 400000 of them read from the cache and 0 written to it, and 0 output tokens
    When the user sends a message
    Then the answer costs 0.48

  Scenario: OpenRouter's reported cost is the cost of the call
    Given the provider "openrouter" of kind "openai" at "https://openrouter.ai/api/v1" offers "anthropic/claude-opus-5.5"
    And the model answers using 5000 input and 700 output tokens, the provider reporting a cost of 0.0342
    When the user sends a message
    Then the answer costs 0.0342
    And the month's spending is 0.0342

  Scenario: a server other than the provider's own API gets no built-in price
    Given the provider "proxy" of kind "anthropic" at "https://llm.example.com" offers "claude-sonnet-5-5"
    And the model answers using 1000000 input and 100000 output tokens
    When the user sends a message
    Then the answer's cost is unknown

  Scenario: the user's price grid overrides the built-in prices
    Given the provider "anthropic" of kind "anthropic" at "" offers "claude-sonnet-5-5"
    And the price grid prices "claude-*" of "anthropic" at 1 per million input and output tokens
    And the model answers using 1000000 input and 1000000 output tokens
    When the user sends a message
    Then the answer costs 2.00

  Scenario Outline: with a budget in another currency, only the user's grid prices a call
    Given the provider "<provider>" of kind "openai" at "<url>" offers "<model>"
    And a monthly budget in "EUR"
    And the model answers using 1000000 input and 100000 output tokens, the provider reporting a cost of 0.50
    When the user sends a message
    Then the answer's cost is unknown

    Examples:
      | provider   | url                          | model                    |
      | openrouter | https://openrouter.ai/api/v1 | anthropic/claude-opus-5.5 |
      | openai     | https://api.openai.com/v1    | gpt-5.4                  |

  Scenario: with a budget in another currency, the user's grid still prices a call
    Given the provider "anthropic" of kind "anthropic" at "" offers "claude-sonnet-5-5"
    And a monthly budget in "EUR"
    And the price grid prices "claude-sonnet-5-5" of "anthropic" at 2 per million input and output tokens
    And the model answers using 1000000 input and 0 output tokens
    When the user sends a message
    Then the answer costs 2.00
