# language: en
@F15-5
Feature: Titles written by the light model
  A conversation is first titled after the first line of its first
  message. Once its first turn ended properly, the light model (ADR 0098)
  writes a short title from the first message and the first reply, in the
  background: the end of the turn never waits for it, and the conversation
  list shows the new title as soon as it is saved.

  The answer is untrusted: only its first line is kept, as plain text,
  without quotes, markdown or a final period, cut at 60 characters. A title
  the user chose is never replaced, even when they rename the conversation
  while the light model writes. A failed or slow call, the titles switch
  off, a failed or cancelled first turn, a later turn, an incognito
  conversation held in memory: the title stays the one of the first
  message.

  The scenarios run the session, the history switch and the conversation
  service over a real SQLite database; the main model and the light model
  are scripted fakes.

  Background:
    Given the light model "lmstudio" is chosen with the titles switch on

  Scenario: the first finished turn is titled by the light model
    Given the light model writes the title "Three days in Lisbon"
    When the user sends "Can you plan a trip to Lisbon for me next month?" and the model answers "Here is a three-day plan."
    Then the conversation's title is "Three days in Lisbon"
    And the conversation list shows "Three days in Lisbon"
    And the interface was told the conversations changed after the title was saved
    And the light model was sent the first message and the reply between their tags
    And the light model was asked for a title in the language of the first message

  Scenario: a later turn never changes the title
    Given the light model writes the title "Three days in Lisbon"
    And the user sent "Plan a trip to Lisbon" and the model answered "Here is a plan."
    When the user sends "Add a day in Porto" and the model answers "Done."
    Then the conversation's title is "Three days in Lisbon"
    And the light model was asked 1 time

  Scenario: a failed first turn keeps the title of the first message
    Given the light model writes the title "Three days in Lisbon"
    When the user sends "Plan a trip to Lisbon" and the model fails
    Then the conversation's title is "Plan a trip to Lisbon"
    And the light model was asked 0 times

  Scenario: a cancelled first turn keeps the title of the first message
    Given the light model writes the title "Three days in Lisbon"
    When the user sends "Plan a trip to Lisbon" and stops the answer
    Then the conversation's title is "Plan a trip to Lisbon"
    And the light model was asked 0 times

  Scenario: a conversation renamed during its first turn keeps the user's title
    Given the light model writes the title "Three days in Lisbon"
    When the user sends "Plan a trip to Lisbon", renames the conversation "Holidays" while the model answers, and the model answers "Here is a plan."
    Then the conversation's title is "Holidays"

  Scenario: a conversation renamed while the light model writes keeps the user's title
    Given the light model writes the title "Three days in Lisbon" once the user renamed the conversation "Holidays"
    When the user sends "Plan a trip to Lisbon" and the model answers "Here is a plan."
    Then the conversation's title is "Holidays"
    And the light model was asked 1 time

  Scenario: a failed light model call keeps the title of the first message
    Given the light model fails
    When the user sends "Plan a trip to Lisbon" and the model answers "Here is a plan."
    Then the conversation's title is "Plan a trip to Lisbon"
    And no error reached the interface

  Scenario: a slow light model keeps the title of the first message
    Given the light model does not answer in time
    When the user sends "Plan a trip to Lisbon" and the model answers "Here is a plan."
    Then the conversation's title is "Plan a trip to Lisbon"
    And no error reached the interface

  Scenario: with the titles switch off, the light model is not asked
    Given the titles switch is off
    And the light model writes the title "Three days in Lisbon"
    When the user sends "Plan a trip to Lisbon" and the model answers "Here is a plan."
    Then the conversation's title is "Plan a trip to Lisbon"
    And the light model was asked 0 times

  Scenario: an incognito conversation held in memory keeps the title of the first message
    Given incognito is on with the history switch
    And the light model writes the title "Three days in Lisbon"
    When the user sends "Plan a trip to Lisbon" and the model answers "Here is a plan."
    Then the conversation's title is "Plan a trip to Lisbon"
    And the light model was asked 0 times

  Scenario Outline: the light model's answer is cleaned into a title
    Given the light model answers <answer>
    When the user sends "Plan a trip to Lisbon" and the model answers "Here is a plan."
    Then the conversation's title is <title>

    Examples:
      | answer                                                                                  | title                                                           |
      | "\"Three days in Lisbon\""                                                              | "Three days in Lisbon"                                          |
      | "**Three days in Lisbon.**"                                                             | "Three days in Lisbon"                                          |
      | "\n# Three days in Lisbon\nI chose this title because the user wants a short trip."     | "Three days in Lisbon"                                          |
      | "A very long title about a three-day trip to Lisbon with museums, food and the seaside" | "A very long title about a three-day trip to Lisbon with mus…" |
      | "\"\"\n\n"                                                                              | "Plan a trip to Lisbon"                                         |
