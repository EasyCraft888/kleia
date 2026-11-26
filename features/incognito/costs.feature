# language: en
@E15-5
Feature: Incognito costs
  While incognito is on, every model call is still recorded in the usage
  ledger, so the budget and the costs screen keep counting it. The record
  keeps its provider, model, tokens, cost and time, but carries no
  conversation, so the spending cannot be traced back to one. There is no
  cost switch: this holds whatever the incognito switches are. With incognito
  off, usage is recorded with its conversation as before.

  On the costs screen the usage without a conversation is counted in the
  month, day and provider totals like any other. In the per-conversation
  totals it is one single "incognito" line, with no title and no conversation
  to open. Nothing about it is shown as a deleted conversation.

  Background:
    Given it is 2026-11-21 at noon for the incognito costs
    And the model "claude-sonnet-5-5" of "anthropic" costs 1.00 EUR per million input tokens and 1.00 EUR per million output tokens

  Scenario Outline: a turn in incognito is recorded without its conversation, whatever the switches
    Given incognito is turned on with <switches>
    When the user sends a message that uses 1000000 input and 500000 output tokens
    Then the ledger holds one usage record for "anthropic" "claude-sonnet-5-5" with 1000000 input and 500000 output tokens costing 1.50 EUR on 2026-11-21
    And that usage record has no conversation

    Examples:
      | switches                         |
      | all the switches in effect       |
      | the History switch not in effect |
      | no switch in effect              |

  Scenario: usage with incognito off is recorded with its conversation
    Given incognito stays off for the incognito costs
    When the user sends a message that uses 1000000 input and 500000 output tokens
    Then the ledger holds one usage record for "anthropic" "claude-sonnet-5-5" with 1000000 input and 500000 output tokens costing 1.50 EUR on 2026-11-21
    And that usage record belongs to the conversation the user is in

  Scenario: incognito usage counts toward the monthly budget and its notification fires
    Given a monthly budget of 1.00 EUR for the incognito costs
    And 0.60 EUR were already spent this month in the conversation "Invoices"
    And no budget notification was sent
    And incognito is turned on with all the switches in effect
    When the user sends a message that uses 500000 input and 0 output tokens
    Then the monthly budget is "exceeded" with 1.10 EUR spent of 1.00 EUR
    And one budget notification was sent for 1.10 EUR spent of 1.00 EUR

  Scenario: the costs screen counts incognito usage in its month, day and provider totals
    Given 1.00 EUR were already spent this month in the conversation "Invoices"
    And incognito is turned on with all the switches in effect
    And the user sent a message that used 1000000 input and 500000 output tokens
    When the user opens the incognito costs screen
    Then the month totals 2500000 tokens and 2.50 EUR
    And the day 2026-11-21 costs 2.50 EUR on the incognito costs screen
    And the provider "anthropic" totals 2500000 tokens and 2.50 EUR

  Scenario: the per-conversation totals show incognito usage as one line, without title or link
    Given 1.00 EUR were already spent this month in the conversation "Invoices"
    And incognito is turned on with all the switches in effect
    And the user sent a message that used 1000000 input and 500000 output tokens
    And the user turned incognito off and on again
    And the user sent a message that used 200000 input and 0 output tokens
    When the user opens the incognito costs screen
    Then the incognito costs screen lists these conversation lines, in this order:
      | line      | title    | tokens  | cost | models                        |
      | incognito |          | 1700000 | 1.70 | claude-sonnet-5-5 (anthropic) |
      | Invoices  | Invoices | 1000000 | 1.00 | claude-sonnet-5-5 (anthropic) |
    And the incognito line has no title, no conversation to open and is not shown as deleted

  @E37-2
  Scenario: the model calls of a sub-agent in incognito are recorded without the conversation, and nothing is saved
    Given the model "claude-opus-5-5" of "anthropic" costs 2.00 EUR per million input tokens and 4.00 EUR per million output tokens
    And incognito is turned on with all the switches in effect
    When the user sends a message that a sub-agent on "anthropic" "claude-opus-5-5" carries out with 1000000 input and 500000 output tokens
    Then the ledger holds one usage record for "anthropic" "claude-opus-5-5" with 1000000 input and 500000 output tokens costing 4.00 EUR on 2026-11-21
    And that usage record has no conversation
    And nothing of the incognito conversation is saved
