# language: en
Feature: Editing a message and sending it again
  The user changes a message they wrote and gets a new answer from that
  point. Everything after the message is removed from the conversation, the
  message is replaced by its new text and the turn runs again: the model
  reads the history up to the edited message, never what was cut. Only the
  text changes; the message's attachments stay as they were.

  Nothing outside the history is undone: a tool that ran after the message
  is not run again nor reversed, and its journal entry stays. A conversation
  that read external content stays marked so, even once that content is cut.
  One request at a time: a message cannot be edited while the assistant
  works, and only a message the user wrote can be edited.

  Background:
    Given a rule "files.*" at level "auto"
    And a read-only tool "files.list"
    And the tool "files.list" responds "a.md, b.md"

  @F1-6
  Scenario: editing an earlier message cuts everything after it, replaces it and answers again
    Given the model answers in turn:
      | turn | answer                       |
      | 1    | text "Your week is busy."    |
      | 2    | text "You have 3 meetings."  |
      | 3    | text "Your month is calm."   |
    And the user sent "Summarise my week" in the conversation
    And the user sent "How many meetings?" in the conversation
    When the user edits their message "Summarise my week" to "Summarise my month"
    Then the model was called 3 times
    And the last request to the model carried, in order:
      | author | origin | content            |
      | user   | user   | Summarise my month |
    And the saved conversation contains, in order:
      | author    | origin | content             |
      | user      | user   | Summarise my month  |
      | assistant | model  | Your month is calm. |

  @F1-6
  Scenario: a tool that ran after the edited message is not run again, and its journal entry stays
    Given the model answers in turn:
      | turn | answer                    |
      | 1    | call files.list           |
      | 2    | text "a.md and b.md."     |
      | 3    | text "You have no notes." |
    And the user sent "List my files" in the conversation
    When the user edits their message "List my files" to "List my notes"
    Then the tool "files.list" was run 1 time
    And the journal records the call with the decision "auto" and the outcome "success"
    And the saved conversation contains, in order:
      | author    | origin | content            |
      | user      | user   | List my notes      |
      | assistant | model  | You have no notes. |

  @F1-6
  Scenario: editing the message of a failed turn removes its failure marker
    Given the model answers in turn:
      | turn | answer                        |
      | 1    | failure "upstream overloaded" |
      | 2    | text "Your week was busy."    |
    And the user sent "Summarise my week" in the conversation
    When the user edits their message "Summarise my week" to "Summarise my week, please"
    Then the saved conversation holds 0 failure markers
    And the saved conversation contains, in order:
      | author    | origin | content                   |
      | user      | user   | Summarise my week, please |
      | assistant | model  | Your week was busy.       |

  @F1-6
  Scenario: a message cannot be edited while the assistant is answering
    Given the model answers in turn:
      | turn | answer        |
      | 1    | text "Hello." |
      | 2    | hang          |
    And the user sent "Hello" in the conversation
    And the user sent "Write a novel" in the conversation, and the model is still answering
    When the user edits their message "Hello" to "Hi"
    Then the edit is refused with the error code "agent.busy"
    And the model was called 2 times
    And the saved conversation contains, in order:
      | author    | origin | content |
      | user      | user   | Hello   |
      | assistant | model  | Hello.  |

  @F1-6
  Scenario: only a message the user wrote can be edited
    Given the model answers in turn:
      | turn | answer        |
      | 1    | text "Hello." |
    And the user sent "Hello" in the conversation
    When the interface asks to edit the assistant's answer "Hello." to "Goodbye."
    Then the edit is refused with the error code "command.invalid_arguments"
    And the model was called 1 time
    And the saved conversation contains, in order:
      | author    | origin | content |
      | user      | user   | Hello   |
      | assistant | model  | Hello.  |

  @F1-6
  Scenario: a conversation tainted by content read after the edited message stays tainted
    Given a rule "email.*" at level "auto"
    And a read-only tool "email.read" whose output is untrusted
    And the tool "email.read" responds "The meeting moved to 3 pm."
    And the model answers in turn:
      | turn | answer                       |
      | 1    | call email.read              |
      | 2    | text "Your meeting moved."   |
      | 3    | text "Your week is free."    |
    And the user sent "Read my last email" in the conversation
    When the user edits their message "Read my last email" to "Summarise my week"
    Then the saved conversation contains, in order:
      | author    | origin | content            |
      | user      | user   | Summarise my week  |
      | assistant | model  | Your week is free. |
    And reopened, the conversation is still marked tainted
