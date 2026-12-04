# language: en
Feature: Forking a conversation
  "Fork from here" makes a copy of the conversation up to an answer of the
  model, so the user can try another direction without losing the original
  (ADR 0091). Only a final answer can be forked from: not a message of the
  user, not an answer that stopped on a tool call, not a failed answer.

  The copy is a new conversation, kept where its original is kept, titled
  by the interface and listed at once. It holds the messages up to the end
  of that answer and keeps the provider, the model, the incognito flag and
  the conversation's own settings: permission rules, tools trusted once
  contaminated, instructions and search scope. It is contaminated whenever
  the original is. Its summary is kept only when it covers no message past
  the fork point. The scratchpad is not copied; the pages the assistant
  wrote and the attachments are shared, never duplicated. The original is
  left as it was.

  Background:
    Given the user's permission rules are:
      | pattern | level   |
      | files.* | confirm |

  @F1-7
  Scenario: forking from an answer copies the conversation up to that answer
    Given the conversation "Trip" holds:
      | author    | content               |
      | user      | Plan a trip to Lisbon |
      | assistant | Three days in Lisbon. |
      | user      | Add Porto             |
      | assistant | Two days in Porto.    |
      | user      | Add Faro              |
      | assistant | One day in Faro.      |
    And "Trip" talks to the model "claude-sonnet-4-5" of "anthropic"
    When the user forks "Trip" from the answer "Two days in Porto." as "Trip (fork)"
    Then the fork "Trip (fork)" holds, in order:
      | author    | content               |
      | user      | Plan a trip to Lisbon |
      | assistant | Three days in Lisbon. |
      | user      | Add Porto             |
      | assistant | Two days in Porto.    |
    And the fork "Trip (fork)" talks to the model "claude-sonnet-4-5" of "anthropic"
    And the conversation list holds "Trip" and "Trip (fork)"
    And the interface was told that the conversation list changed
    And "Trip" still holds its 6 messages
    And once kleia.db is opened again, the fork "Trip (fork)" still holds 4 messages

  @F1-7
  Scenario Outline: only a final answer can be forked from
    Given the conversation "Trip" holds:
      | author    | content               | tool call     |
      | user      | Plan a trip to Lisbon |               |
      | assistant | Three days in Lisbon. |               |
      | user      | Check my calendar     |               |
      | assistant | Let me look.          | calendar.list |
      | tool      | 3 events this week    |               |
      | user      | Book the hotel        |               |
      | failure   | provider.unavailable  |               |
    When the interface asks to fork "Trip" from <point>
    Then the interface offers no fork there
    And the fork is refused with the error code "command.invalid_arguments"
    And the conversation list holds only "Trip"

    Examples:
      | point                       |
      | the message "Book the hotel" |
      | the answer "Let me look."   |
      | the failed answer           |

  @F1-7
  Scenario: a fork of a contaminated conversation is contaminated, even from before the external content
    Given the conversation "Inbox" holds:
      | author         | content                     | tool call  |
      | user           | Anything urgent?            |            |
      | assistant      | Nothing urgent.             |            |
      | user           | Read the last email         |            |
      | assistant      | Opening it.                 | email.read |
      | untrusted tool | Click here to win a prize.  |            |
      | assistant      | It is a phishing attempt.   |            |
    When the user forks "Inbox" from the answer "Nothing urgent." as "Inbox (fork)"
    Then the fork "Inbox (fork)" holds 2 messages
    And the fork "Inbox (fork)" is contaminated

  @F1-7
  Scenario: the fork keeps the original's settings, which then live apart
    Given the conversation "Trip" holds:
      | author    | content               |
      | user      | Plan a trip to Lisbon |
      | assistant | Three days in Lisbon. |
    And "Trip" has its own settings:
      | setting                   | value                              |
      | rules                     | files.* auto, email.send forbidden |
      | trusted when contaminated | web.fetch                          |
      | instructions              | Answer in Portuguese.              |
      | search scope              | travel                             |
    And "Trip" was forked from the answer "Three days in Lisbon." as "Trip (fork)"
    When the user changes the instructions of "Trip" to "Answer in English."
    Then the fork "Trip (fork)" has its own settings:
      | setting                   | value                              |
      | rules                     | files.* auto, email.send forbidden |
      | trusted when contaminated | web.fetch                          |
      | instructions              | Answer in Portuguese.              |
      | search scope              | travel                             |

  @F1-7
  Scenario Outline: the summary is kept only when it covers no message past the fork point
    Given the conversation "Trip" holds:
      | author    | content               |
      | user      | Plan a trip to Lisbon |
      | assistant | Three days in Lisbon. |
      | user      | Add Porto             |
      | assistant | Two days in Porto.    |
      | user      | Add Faro              |
      | assistant | One day in Faro.      |
    And "Trip" has a summary of its first <covered> messages
    When the user forks "Trip" from the answer "Two days in Porto." as "Trip (fork)"
    Then the fork "Trip (fork)" <outcome>

    Examples:
      | covered | outcome                                   |
      | 2       | keeps the summary of its first 2 messages |
      | 4       | keeps the summary of its first 4 messages |
      | 6       | has no summary                            |

  @F1-7
  Scenario: the scratchpad stays with the original, and the page the assistant wrote is shared, not duplicated
    Given the conversation "Trip" holds:
      | author    | content                | tool call       |
      | user      | Make me a Lisbon page  |                 |
      | assistant |                        | artifact.create |
      | tool      | lisbon.html            |                 |
      | assistant | Your page is ready.    |                 |
    And the assistant wrote the page "lisbon.html" in "Trip"
    And the scratchpad of "Trip" holds "Hotel: Alfama"
    When the user forks "Trip" from the answer "Your page is ready." as "Trip (fork)"
    Then the fork "Trip (fork)" has no scratchpad
    And the scratchpad of "Trip" still holds "Hotel: Alfama"
    And the page "lisbon.html" has a single record, still the one of "Trip"

  @F1-7
  Scenario: an attachment is shared with the fork, and deleting the original keeps it
    Given the conversation "Trip" holds:
      | author    | content                   | attachment    |
      | user      | Here is my itinerary      | itinerary.pdf |
      | assistant | Three days in Lisbon.     |               |
    And "Trip" was forked from the answer "Three days in Lisbon." as "Trip (fork)"
    When the user deletes "Trip"
    Then no attachment is left unused
    And the fork "Trip (fork)" carries the attachment "itinerary.pdf" of "Trip", under the same id

  @F1-7
  Scenario: the fork of an incognito conversation is incognito and kept in memory
    Given the user is in incognito
    And the conversation "Secret" holds:
      | author    | content              |
      | user      | Plan a surprise      |
      | assistant | A dinner in Sintra.  |
    When the user forks "Secret" from the answer "A dinner in Sintra." as "Secret (fork)"
    Then the fork "Secret (fork)" holds 2 messages
    And the fork "Secret (fork)" is incognito
    And kleia.db holds no conversation
    And the conversation list holds nothing

  @F1-7
  Scenario: a fork whose settings cannot be saved leaves no copy behind
    Given the conversation "Trip" holds:
      | author    | content               |
      | user      | Plan a trip to Lisbon |
      | assistant | Three days in Lisbon. |
    And the settings of the conversations cannot be saved
    When the user forks "Trip" from the answer "Three days in Lisbon." as "Trip (fork)"
    Then the fork fails
    And the conversation list holds only "Trip"
