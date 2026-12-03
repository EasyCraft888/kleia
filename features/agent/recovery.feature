# language: en
Feature: Recovering a failed turn
  A turn that ends in an error (the model failing, the user stopping it, the
  turn limit) leaves a failure marker at the end of the conversation: its
  error code and params, never human text. The marker is saved with the
  conversation, shown again when it is reopened, and never sent to the model.
  Retry removes the marker and resumes the loop from the history as it
  stands: completed answers and tool results are kept, a tool that already
  ran is not run again, and text streamed before the failure is dropped.
  After the turn limit, the same action reads "Continue" and gives a fresh
  budget of model calls on top of the existing history.

  Background:
    Given a rule "files.*" at level "auto"
    And a read-only tool "files.list"
    And the tool "files.list" responds "a.md, b.md"

  @F1-1
  Scenario: a model failure leaves a failure marker, shown again once the conversation is reopened
    Given the model answers in turn:
      | turn | answer                        |
      | 1    | failure "upstream overloaded" |
    When the user sends "Summarise my week" in the conversation
    Then the saved conversation contains, in order:
      | author    | origin | content              |
      | user      | user   | Summarise my week    |
      | assistant | model  | failure model.failed |
    And reopened, the conversation shows the failure "model.failed" on its last answer

  @F1-1
  Scenario: stopping the assistant leaves a cancellation marker and none of the text already streamed
    Given the model answers in turn:
      | turn | answer               |
      | 1    | text "I am thinking" |
      | 1    | hang                 |
    When the user sends "Write a novel" in the conversation, then stops it during the model's answer
    Then the saved conversation contains, in order:
      | author    | origin | content           |
      | user      | user   | Write a novel     |
      | assistant | model  | failure cancelled |
    And reopened, the conversation shows the failure "cancelled" on its last answer

  @F1-1
  Scenario: the turn limit leaves a marker carrying the limit
    Given the model requests "files.list" at every turn, without ever concluding
    When the user sends "Tidy up my files" in the conversation
    Then the model was called 20 times
    And the last message of the saved conversation is "failure agent.turn_limit max=20"
    And reopened, the conversation shows the failure "agent.turn_limit max=20" on its last answer

  @F1-1
  Scenario: a failure marker is never sent to the model
    Given the model answers in turn:
      | turn | answer                        |
      | 1    | failure "upstream overloaded" |
      | 2    | text "Here is your week."     |
    And the user sent "Summarise my week" in the conversation
    When the user sends "Try again, please" in the conversation
    Then the model was called 2 times
    And no request to the model carried a failure marker
    And the saved conversation contains, in order:
      | author    | origin | content              |
      | user      | user   | Summarise my week    |
      | assistant | model  | failure model.failed |
      | user      | user   | Try again, please    |
      | assistant | model  | Here is your week.   |

  @F1-1
  Scenario: retry resumes after the tool that already ran, without running it again
    Given the model answers in turn:
      | turn | answer                        |
      | 1    | call files.list               |
      | 2    | failure "upstream overloaded" |
      | 3    | text "a.md and b.md."         |
    And the user sent "List my files" in the conversation
    When the user retries the failed turn
    Then the tool "files.list" was run 1 time
    And at turn 3, the model receives the following results:
      | tool       | outcome | content    |
      | files.list | success | a.md, b.md |
    And the saved conversation contains, in order:
      | author    | origin | content         |
      | user      | user   | List my files   |
      | assistant | model  | call files.list |
      | tool      | tool   | a.md, b.md      |
      | assistant | model  | a.md and b.md.  |

  @F1-1
  Scenario: continue after the turn limit gives a fresh budget of model calls on top of the history
    Given the model requests "files.list" at every turn, without ever concluding
    And the user sent "Tidy up my files" in the conversation
    When the user continues the failed turn
    Then the model was called 40 times
    And the tool "files.list" was run 40 times
    And at turn 21, the model receives the 20 earlier tool results
    And the last message of the saved conversation is "failure agent.turn_limit max=20"
    And the saved conversation holds 1 failure marker

  @F1-1
  Scenario: text streamed before a failure is dropped and the retry streams a new answer
    Given the model answers in turn:
      | turn | answer                       |
      | 1    | text "Your week was "        |
      | 1    | failure "connection reset"   |
      | 2    | text "Your week was busy."   |
    And the user sent "Summarise my week" in the conversation
    When the user retries the failed turn
    Then the retry streams "Your week was busy."
    And the saved conversation contains, in order:
      | author    | origin | content             |
      | user      | user   | Summarise my week   |
      | assistant | model  | Your week was busy. |

  @F1-2
  Scenario Outline: a model failure with a named cause is saved with its cause and its provider
    Given the provider "anthropic" fails because <cause>
    When the user sends "Summarise my week" in the conversation
    Then the last message of the saved conversation is "failure <failure>"
    And reopened, the conversation shows the failure "<failure>" on its last answer

    Examples:
      | cause                                          | failure                                              |
      | it refuses the key                             | model.unauthorized provider=anthropic                |
      | it limits requests and asks to wait 30 seconds | model.rate_limited provider=anthropic retry_after=30 |
      | it limits requests without saying how long     | model.rate_limited provider=anthropic                |
      | it cannot be reached                           | model.unreachable provider=anthropic                 |

  @F1-3
  Scenario: a model that sent nothing in time leaves a failure marker naming the timeout
    Given the provider "lmstudio" fails because it sends nothing in time
    When the user sends "Summarise my week" in the conversation
    Then the last message of the saved conversation is "failure model.unreachable provider=lmstudio reason=timeout"
    And reopened, the conversation shows the failure "model.unreachable provider=lmstudio reason=timeout" on its last answer

  @F1-3
  Scenario: retrying a turn that timed out streams a new answer and leaves no marker
    Given the provider "lmstudio" fails because it sends nothing in time, then answers "Your week was busy."
    And the user sent "Summarise my week" in the conversation
    When the user retries the failed turn
    Then the retry streams "Your week was busy."
    And the saved conversation contains, in order:
      | author    | origin | content             |
      | user      | user   | Summarise my week   |
      | assistant | model  | Your week was busy. |

  @F1-1
  Scenario: a conversation that did not fail cannot be retried
    Given the model answers in turn:
      | turn | answer        |
      | 1    | text "Hello." |
    And the user sent "Hello" in the conversation
    When the user retries the failed turn
    Then the retry is refused with the error code "agent.not_resumable"
    And the model was called 1 time
    And the saved conversation contains, in order:
      | author    | origin | content |
      | user      | user   | Hello   |
      | assistant | model  | Hello.  |
