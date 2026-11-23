# language: en
@conversations-delete
Feature: Deleting a conversation and reusing an empty one
  The user deletes a conversation from its menu in the list: it is gone from
  the list and from the search, for good. A reply still being written in it
  is stopped first, so that nothing saves the conversation again.

  Asking for a new conversation while the current one is still empty keeps
  the current one, so that empty conversations do not pile up in the list.

  Scenario: a deleted conversation leaves the list and the search
    Given the user works with incognito off
    And the user opened a new conversation
    And the user sent "Prepare the quarterly report" and read the answer
    When the user deletes the current conversation
    Then the conversation list is empty
    And searching the history for "quarterly" finds nothing
    And the frontend was told that the conversation list changed

  Scenario: deleting a conversation stops the reply being written in it
    Given the user works with incognito off
    And the user opened a new conversation
    And a reply to "Draft the minutes" is still being written
    When the user deletes the current conversation
    Then the reply is no longer being written
    And the conversation list is empty

  Scenario: deleting an unknown conversation is an error code
    When the user deletes the conversation "nowhere" from the list
    Then the deletion is refused with the code "conversation.not_found"

  Scenario: a new conversation reuses the current one while it is empty
    Given the user works with incognito off
    And the user opened a new conversation
    When the user opens a new conversation again
    Then the current conversation is the same one
    And the history holds 1 conversation

  Scenario: a new conversation is created once the current one holds a message
    Given the user works with incognito off
    And the user opened a new conversation
    And the user sent "Prepare the quarterly report" and read the answer
    When the user opens a new conversation again
    Then the current conversation is a new one
    And the history holds 2 conversations
