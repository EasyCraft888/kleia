# language: en
@E7-14
Feature: Per-message tokens and cost
  Every assistant answer shows what it cost, in tokens and in money, right
  under it.

  Scenario Outline: an answer shows its tokens and cost in the active locale
    Given an answer that used 1240 input and 380 output tokens for 0.02 EUR
    When the conversation is opened in "<locale>"
    Then the answer shows "<line>"

    Examples:
      | locale | line                         |
      | en     | 1,240 → 380 tokens · €0.02   |
      | fr     | 1 240 → 380 tokens · 0,02 €  |

  Scenario: an answer made of several model calls shows the sum and the detail on demand
    Given an answer made of two model calls of 800 → 120 tokens for 0.01 EUR and 440 → 260 tokens for 0.01 EUR
    When the conversation is opened in "en"
    Then the answer shows "1,240 → 380 tokens · €0.02"
    When I open the detail "2 model calls"
    Then the detail lists "Call 1: 800 → 120 tokens · €0.01" and "Call 2: 440 → 260 tokens · €0.01"

  Scenario: a local model costs nothing, an unpriced remote model has an unknown cost
    Given an answer of a local model and an answer of a remote model missing from the price grid
    When the conversation is opened in "en"
    Then the answers show "€0.00" and "cost unknown"

  Scenario: a message recorded before per-message usage shows no cost line
    Given an answer without recorded usage
    When the conversation is opened in "en"
    Then the answer shows no cost line
