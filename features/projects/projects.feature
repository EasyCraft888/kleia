# language: en
Feature: Projects and their conversations
  A project groups conversations (ADR 0082). The user creates, renames,
  archives and deletes projects; they are kept in kleia.db. A conversation
  belongs to no project or to one: it can be created inside a project, and
  moved into one, out of it or to another. Moving a conversation re-applies
  the project's defaults to it: what its own settings hold above the new
  ceiling is dropped, and the user is told what. Deleting a project that
  still holds conversations asks what to do with them.

  Background:
    Given the user's rules for projects are:
      | pattern    | level   |
      | files.*    | confirm |
      | email.send | confirm |

  @E30-2
  Scenario: a created project is kept in kleia.db
    When the user creates the project "Acme"
    And kleia.db is reopened with the projects
    Then the projects are:
      | name | archived |
      | Acme | no       |

  @E30-2
  Scenario Outline: a project name the user cannot use is refused
    Given the project "Acme" exists
    When the user creates the project "<name>"
    Then the project change is refused with the code "<code>"
    And the projects are:
      | name | archived |
      | Acme | no       |

    Examples:
      | name                                                                                                  | code                  |
      |                                                                                                       | project.name_empty    |
      | ACME                                                                                                  | project.name_taken    |
      | An exceedingly long project name that goes on and on well past the one hundred characters it may hold | project.name_too_long |

  @E30-2
  Scenario: renaming a project keeps its conversations
    Given the project "Acme" exists
    And the user starts a conversation in the project "Acme"
    When the user renames the project "Acme" to "Acme Corp"
    Then the projects are:
      | name      | archived |
      | Acme Corp | no       |
    And the conversation belongs to the project "Acme Corp"

  @E30-2
  Scenario: an archived project keeps its conversations and takes no new one
    Given the project "Acme" exists
    And the user starts a conversation in the project "Acme"
    When the user archives the project "Acme"
    Then the projects are:
      | name | archived |
      | Acme | yes      |
    And the conversation belongs to the project "Acme"
    And starting a conversation in the project "Acme" is refused with the code "project.archived"

  @E30-2
  Scenario: unarchiving a project restores it
    Given the project "Acme" exists
    And the user archives the project "Acme"
    When the user unarchives the project "Acme"
    Then the projects are:
      | name | archived |
      | Acme | no       |
    And the user can start a conversation in the project "Acme"

  @E30-2
  Scenario: a conversation started in a project belongs to it
    Given the project "Acme" exists
    When the user starts a conversation in the project "Acme"
    Then the conversation belongs to the project "Acme"
    And the conversations of the project "Acme" are that conversation only
    And the conversation list shows the conversation in the project "Acme"

  @E30-2
  Scenario Outline: a conversation moves into a project, out of it or to another
    Given the projects "Acme" and "Globex" exist
    And a conversation in <from>
    When the user moves the conversation to <to>
    Then the conversation belongs to <to>
    And the conversation list shows the conversation in <to>

    Examples:
      | from                 | to                     |
      | no project           | the project "Acme"     |
      | the project "Acme"   | no project             |
      | the project "Acme"   | the project "Globex"   |

  @E30-2
  Scenario: moving a conversation drops what its own settings hold above the new ceiling
    Given the project "Acme" exists
    And a conversation in no project whose own settings are:
      | pattern    | level   |
      | files.*    | auto    |
      | email.send | confirm |
    And the conversation trusts "files.read" even when contaminated in its settings
    And the conversation searches in its own scope "Legal"
    And the user has since made their rules for projects:
      | pattern    | level     |
      | files.*    | confirm   |
      | email.send | confirm   |
      | files.read | forbidden |
    When the user moves the conversation to the project "Acme"
    Then the conversation belongs to the project "Acme"
    And the conversation's own settings now hold the rules:
      | pattern    | level   |
      | email.send | confirm |
    And the conversation no longer trusts any tool when contaminated
    And the conversation no longer chooses its search scope
    And the user is told the move dropped the rules "files.*" and the grants "files.read"
    And the conversation's session approvals are forgotten

  @E30-2
  Scenario: an incognito conversation never joins a project
    Given the project "Acme" exists
    And the user works in an incognito conversation
    When the user moves the conversation to the project "Acme"
    Then the project change is refused with the code "project.incognito"
    And the conversations of the project "Acme" are none

  @E30-2
  Scenario: deleting a project that holds conversations asks what to do with them
    Given the project "Acme" exists
    And the user starts a conversation in the project "Acme"
    When the user deletes the project "Acme" without saying what to do with its conversations
    Then the project change is refused with the code "project.not_empty"
    And the projects are:
      | name | archived |
      | Acme | no       |
    And the conversation belongs to the project "Acme"

  @E30-2
  Scenario: deleting a project can move its conversations out
    Given the project "Acme" exists
    And the user starts a conversation in the project "Acme"
    When the user deletes the project "Acme" and moves its conversations out
    Then there is no project
    And the conversation belongs to no project

  @E30-2
  Scenario: deleting a project can delete its conversations
    Given the project "Acme" exists
    And the user starts a conversation in the project "Acme"
    When the user deletes the project "Acme" with its conversations
    Then there is no project
    And the conversation no longer exists in the history
