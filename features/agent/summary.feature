# language: en
Feature: Summary of long conversations
  Beyond a threshold of the model's context window, the oldest messages are
  summarised by the model; the recent messages are sent to it whole. The full
  history is kept for display, and the tainted state survives the summary.

  Background:
    Given the agent's model has a context window of 1000 tokens
    And the model summarises the old messages as "Summary of the previous exchanges."
    And the model answers in turn:
      | turn | answer                    |
      | 1    | text "Here is what next." |

  @E3-7
  Scenario: beyond the threshold, the old messages are summarised and the recent ones stay whole
    Given the conversation already has 10 exchanges of 60 words
    When the user writes "And now?"
    Then the older messages are handed to the summary, starting from "Old request #1:"
    And the model first receives the summary "Summary of the previous exchanges."
    And the recent messages are sent to it whole, starting from "Old request #9:"
    And the assistant answers "Here is what next."
    And the full history is kept

  @E3-7
  Scenario: below the threshold, the conversation is sent whole
    Given the conversation already has 2 exchanges of 60 words
    When the user writes "And now?"
    Then no summary is produced
    And the assistant answers "Here is what next."

  @E3-7
  Scenario: the summary of a tainted conversation stays external content
    Given the conversation is already tainted
    And the conversation already has 10 exchanges of 60 words
    When the user writes "And now?"
    Then the model first receives the summary "Summary of the previous exchanges."
    And the conversation is marked tainted
    And the summary and the summarised transcript are treated as external content
