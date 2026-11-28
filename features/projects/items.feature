# language: en
@E30-7
Feature: Notes, tasks and memory attached to a project
  A note, a task and a memory carry an optional project (ADR 0082). Created
  from a conversation of a project, it gets that project. Inside a project
  conversation the tools of the model see only the project's items: an item
  of another project, or of none, is not found. Outside any project they
  see everything. The knowledge search of a project conversation keeps only
  the notes and memories of the project. The model never reads nor sets the
  project: no tool takes it, no tool result tells it.

  Background:
    Given the projects "Renovation" and "Wedding" exist
    And the items of the projects are:
      | kind   | text                   | project    |
      | note   | Plumbing quotes        | Renovation |
      | note   | Guest list             | Wedding    |
      | note   | Pasta recipes          |            |
      | task   | Call the plumber       | Renovation |
      | task   | Book the venue         | Wedding    |
      | task   | Water the plants       |            |
      | memory | The plumber is Marc    | Renovation |
      | memory | The venue is in Lyon   | Wedding    |
      | memory | The dentist is Anna    |            |

  Scenario Outline: an item the model creates in a project conversation gets the project
    Given the user starts a conversation in the project "Renovation"
    When the model creates the <kind> "<text>" in that conversation
    Then the <kind> "<text>" is attached to the project "Renovation"
    And no tool result of the conversation tells the project "Renovation"

    Examples:
      | kind   | text                     |
      | note   | Tiles for the bathroom   |
      | task   | Order the tiles          |
      | memory | The tiler comes on Monday |

  Scenario: an item the model creates outside any project gets none
    Given a conversation in no project
    When the model creates the task "Buy flowers" in that conversation
    Then the task "Buy flowers" is attached to no project

  Scenario Outline: inside a project, the model sees only the project's items
    Given the user starts a conversation in the project "Renovation"
    When the model calls "<tool>" with <args> in that conversation
    Then the tool result shows "<own>"
    And the tool result shows neither "<other>" nor "<none>"

    Examples:
      | tool          | args               | own                 | other                | none                |
      | notes.list    | {}                 | Plumbing quotes     | Guest list           | Pasta recipes       |
      | notes.search  | {"query": "s"}     | Plumbing quotes     | Guest list           | Pasta recipes       |
      | tasks.list    | {"status": "all"}  | Call the plumber    | Book the venue       | Water the plants    |
      | memory.search | {"query": "is"}    | The plumber is Marc | The venue is in Lyon | The dentist is Anna |

  Scenario Outline: outside any project, the model sees every item
    Given a conversation in no project
    When the model calls "<tool>" with <args> in that conversation
    Then the tool result shows "<own>"
    And the tool result shows "<other>"
    And the tool result shows "<none>"

    Examples:
      | tool          | args               | own                 | other                | none                |
      | notes.list    | {}                 | Plumbing quotes     | Guest list           | Pasta recipes       |
      | tasks.list    | {"status": "all"}  | Call the plumber    | Book the venue       | Water the plants    |
      | memory.search | {"query": "is"}    | The plumber is Marc | The venue is in Lyon | The dentist is Anna |

  Scenario Outline: inside a project, an item of another project or of none is not found
    Given the user starts a conversation in the project "Renovation"
    When the model calls "<tool>" on the <kind> "<text>" in that conversation
    Then the call fails because no <kind> has the id
    And the <kind> "<text>" is unchanged

    Examples:
      | tool           | kind | text             |
      | notes.read     | note | Guest list       |
      | notes.update   | note | Guest list       |
      | notes.delete   | note | Pasta recipes    |
      | tasks.update   | task | Book the venue   |
      | tasks.complete | task | Book the venue   |
      | tasks.delete   | task | Water the plants |

  Scenario: a project that cannot be looked up refuses the tools
    Given the user starts a conversation in the project "Renovation"
    And the project of a conversation can no longer be looked up
    When the model calls "notes.list" with {} in that conversation
    Then the call is refused with the code "command.project_unavailable"

  Scenario: inside a project, the knowledge search keeps only the project's notes and memories
    Given the notes and the memories of the projects are indexed
    And the user starts a conversation in the project "Renovation"
    When the model searches the knowledge for "plumber quotes Marc Guest venue Pasta dentist" in that conversation
    Then the passages found are of the items "Plumbing quotes" and "The plumber is Marc" only

  Scenario: outside any project, the knowledge search keeps every note and memory
    Given the notes and the memories of the projects are indexed
    And a conversation in no project
    When the model searches the knowledge for "plumber quotes Marc Guest venue Pasta dentist" in that conversation
    Then the passages found are of the items "Plumbing quotes", "Guest list", "Pasta recipes", "The plumber is Marc", "The venue is in Lyon" and "The dentist is Anna"

  Scenario: a note the user moves to a project is found there at the next pass
    Given the notes and the memories of the projects are indexed
    And the user moves the note "Guest list" to the project "Renovation"
    And the notes and the memories of the projects are indexed
    And the user starts a conversation in the project "Renovation"
    When the model searches the knowledge for "plumber quotes Marc Guest venue Pasta dentist" in that conversation
    Then the passages found are of the items "Plumbing quotes", "Guest list" and "The plumber is Marc"

  Scenario: a note the user moves out of a project is no longer found there, even before the next pass
    Given the notes and the memories of the projects are indexed
    And the user moves the note "Plumbing quotes" to the project "Wedding"
    And the user starts a conversation in the project "Renovation"
    When the model searches the knowledge for "plumber quotes Marc Guest venue Pasta dentist" in that conversation
    Then the passages found are of the items "The plumber is Marc" only
