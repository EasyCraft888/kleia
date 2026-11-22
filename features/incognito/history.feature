# language: en
@E15-3
Feature: History switch
  While incognito is on with the History switch in effect, conversations live
  in memory only: they are never written to the database, they do not appear
  in the conversation list or the search of a later session, and they are gone
  when they are closed or the app quits. While open they work like any other
  conversation.

  A conversation's incognito status is fixed when it is created and lasts for
  its whole life. Turning incognito on or off closes the current conversation
  (an incognito one is discarded) and opens a new one in the new mode; a
  normal conversation stays persisted as it was, and nothing is persisted
  retroactively. The frontend is told which conversation is now current. With
  incognito off, or on with the History switch not in effect, conversations
  are persisted as usual.

  Scenario: an incognito conversation leaves no trace once the app has restarted
    Given the user works with incognito on and the History switch in effect
    And the user opened a new conversation
    And the user sent "Book a hotel in Lisbon" and read the answer
    When the user quits and reopens the app
    Then the conversation list is empty
    And searching the history for "Lisbon" finds nothing
    And the database file holds no trace of "Lisbon"

  Scenario: an incognito conversation works like any other while it is open
    Given the user works with incognito on and the History switch in effect
    When the user sends "Book a hotel in Lisbon" and reads the answer
    Then the current conversation holds the message "Book a hotel in Lisbon" and the answer "Noted."
    And the current conversation is titled "Book a hotel in Lisbon"

  Scenario: turning incognito on starts a new incognito conversation and keeps the previous one
    Given the user works with incognito off
    And the user opened a new conversation
    And the user sent "Prepare the quarterly report" and read the answer
    When the user activates incognito
    Then the current conversation is a new one
    And the frontend was told that the new conversation is current
    And the previous conversation is still in the history with its messages
    And what the user sends in the current conversation stays out of the database

  Scenario: turning incognito off discards the incognito conversation and starts a normal one
    Given the user works with incognito on and the History switch in effect
    And the user sent "Book a hotel in Lisbon" and read the answer
    When the user deactivates incognito
    Then the previous conversation is discarded
    And the current conversation is a new one
    And the frontend was told that the new conversation is current
    And what the user sends in the current conversation is saved in the database

  Scenario Outline: conversations are persisted as usual when the History switch is not in effect
    Given <state>
    And the user opened a new conversation
    And the user sent "Book a hotel in Lisbon" and read the answer
    When the user quits and reopens the app
    Then the history lists the conversation "Book a hotel in Lisbon"
    And searching the history for "Lisbon" finds the conversation "Book a hotel in Lisbon"

    Examples:
      | state                                                                                              |
      | the user works with incognito off                                                                  |
      | the user works with incognito on and the History switch not in effect                              |
      | the user works with incognito on and the History switch not in effect, then enabled in the settings |

  Scenario: a conversation keeps its incognito status when the History setting changes
    Given the user works with incognito on and the History switch in effect
    And the user sent "Book a hotel in Lisbon" and read the answer
    And the user turned the History switch off in the settings
    When the user sends "Call the plumber" and reads the answer
    Then the current conversation holds 4 messages
    And the database file holds no trace of "Call the plumber"
