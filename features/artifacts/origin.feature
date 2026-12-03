# language: en
@F7-6
Feature: An artifact keeps its contamination origin
  A page the assistant wrote in a conversation that had read external content
  carries that content: reading it back, from another conversation, is
  reading external content. Whoever reads it, the model with the files tools
  or the user attaching it to a message, the reading conversation is treated
  as having read external content, and no setting spares it. A page whose
  content no longer matches its record was changed outside Kleia: its origin
  is unknown, and it contaminates too. A page written in a clean
  conversation, unchanged since, does not. The mark stays when a clean
  conversation changes the page, and nothing marks an artifact as trusted
  (ADR 0088, "Reading an artifact back").

  Background:
    Given the artifacts folder is "Documents/Kleia", which does not exist yet

  Scenario: a page written after reading external content contaminates the conversation that reads it
    Given the conversation "chat-1" has read external content
    And the model created the page "budget.html" with "<h1>Budget</h1>" in the conversation "chat-1"
    When the model reads the page "budget.html" in the new conversation "chat-2"
    Then the model is given "<h1>Budget</h1>" as the content of "budget.html"
    And the conversation "chat-2" is treated as having read external content
    And the reading of "budget.html" is external content in the history of "chat-2"

  Scenario: attached by the user, such a page contaminates the conversation it is sent in
    Given the conversation "chat-1" has read external content
    And the model created the page "budget.html" with "<h1>Budget</h1>" in the conversation "chat-1"
    When the user attaches the page "budget.html" from disk and sends it in the new conversation "chat-2"
    Then the conversation "chat-2", once sent, is treated as having read external content

  Scenario: a page written in a clean conversation, unchanged since, does not contaminate the reader
    Given the model created the page "budget.html" with "<h1>Budget</h1>" in the conversation "chat-1"
    When the model reads the page "budget.html" in the new conversation "chat-2"
    Then the model is given "<h1>Budget</h1>" as the content of "budget.html"
    And the conversation "chat-2" has not read external content

  Scenario: a clean page edited outside Kleia is of unknown origin and contaminates the reader
    Given the model created the page "budget.html" with "<h1>Budget</h1>" in the conversation "chat-1"
    And the user edited "budget.html" in the artifacts folder to "<h1>Budget</h1><p>Rent 900</p>"
    When the model reads the page "budget.html" in the new conversation "chat-2"
    Then the model is given "<h1>Budget</h1><p>Rent 900</p>" as the content of "budget.html"
    And the conversation "chat-2" is treated as having read external content

  Scenario: a change from a clean conversation keeps the mark
    Given the conversation "chat-1" has read external content
    And the model created the page "budget.html" with "<h1>Budget</h1>" in the conversation "chat-1"
    And the model rewrote the page "budget.html" with "<h1>Budget 2027</h1>" in the clean conversation "chat-2"
    When the model reads the page "budget.html" in the new conversation "chat-3"
    Then the record of "budget.html" is still contaminated, with the hash of "<h1>Budget 2027</h1>"
    And the conversation "chat-3" is treated as having read external content

  Scenario: nothing marks an artifact as trusted
    When the user and the assistant look for a way to mark an artifact as trusted
    Then no tool of the assistant on artifacts marks one as trusted
    And no action of the interface on artifacts marks one as trusted
