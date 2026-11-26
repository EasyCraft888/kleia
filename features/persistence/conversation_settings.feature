# language: en
Feature: Per-conversation settings
  Each conversation keeps its own settings (ADR 0069): the permission rules
  it works with and its own instructions. A new conversation gets a copy of
  the rules the user wrote, taken when it is created; changing the user's
  rules later does not change the copy. The settings are stored with the
  conversation in kleia.db and go with it; an incognito conversation keeps
  them in memory only, and they are gone with it. A conversation created
  before conversation settings existed has none: it follows the user's
  current rules.

  Background:
    Given the user's permission rules are:
      | pattern    | level     |
      | files.*    | confirm   |
      | email.send | forbidden |

  @E26-2
  Scenario: a new conversation gets a copy of the user's rules
    When the user starts a new conversation
    Then the conversation's own settings hold the rules:
      | pattern    | level     |
      | files.*    | confirm   |
      | email.send | forbidden |

  @E26-2
  Scenario: changing the user's rules afterwards does not change the copy
    Given the user starts a new conversation
    When the user changes their permission rules to:
      | pattern | level |
      | files.* | auto  |
    Then the conversation's own settings hold the rules:
      | pattern    | level     |
      | files.*    | confirm   |
      | email.send | forbidden |

  @E26-2
  Scenario: an incognito conversation keeps its settings in memory only
    Given the user starts an incognito conversation
    Then the conversation's own settings hold the rules:
      | pattern    | level     |
      | files.*    | confirm   |
      | email.send | forbidden |
    And kleia.db holds no settings for the conversation
    When the user turns incognito off
    Then the incognito conversation's settings are gone

  @E26-2
  Scenario: an old conversation without settings follows the user's current rules
    Given a conversation saved before conversation settings existed
    When the user changes their permission rules to:
      | pattern | level |
      | files.* | auto  |
    Then the conversation has no settings of its own and reads the rules:
      | pattern | level |
      | files.* | auto  |

  @E26-2
  Scenario: the settings survive reopening the database
    Given the user starts a new conversation
    And the user sets the conversation's instructions to "Answer in French."
    When kleia.db is closed and opened again
    Then the conversation's own settings hold the rules:
      | pattern    | level     |
      | files.*    | confirm   |
      | email.send | forbidden |
    And the conversation's instructions are "Answer in French."
