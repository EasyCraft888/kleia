# language: en
Feature: Conversations saved in SQLite
  Conversations are saved in a local SQLite database, with their messages,
  their tool calls, their summary and their tainted state.

  @E6-1
  Scenario: a conversation is reloaded identically
    Given a conversation "Follow-ups" with a call to the tool "email.read" and a summary
    When the conversation is saved and the application restarts
    Then the reloaded conversation is identical to the saved one

  @E6-1
  Scenario: a reopened conversation stays tainted
    Given a conversation "Follow-ups" tainted by an untrusted result
    When the conversation is saved and the application restarts
    Then the reloaded conversation is tainted

  @E6-1
  Scenario: the database schema is versioned
    When the database is created
    Then each schema migration is recorded with its version number
    And reopening the database replays no migration
