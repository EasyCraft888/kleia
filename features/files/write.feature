# language: en
@E8-2
Feature: Files module, create, move and delete
  The files module lets the assistant create a file, move a file or a folder,
  and delete files and empty folders, in the folders the user allowed. Every
  path is checked for writing: a protected zone of the application, a folder
  that contains one, a path outside the allowed folders or a link pointing
  out of them are refused, and the refusal reaches the model with its reason.
  A write never replaces an existing file unless asked to, and never leaves a
  half-written file. By default, creating and moving run on their own while
  deleting waits for the user's confirmation; a rule of the user overrides
  these defaults, and a tainted conversation asks for every change.

  Background:
    Given the user allowed the folder "Documents"
    And "Documents" contains the file "notes/meeting.txt" with "Budget review on Monday"
    And "Documents" contains the file "report.md" with "Quarterly results"

  Scenario: create a file, its missing folders included
    When the model creates the file "plans/2026/agenda.md" with "Monday: budget"
    Then the call to "files.create" succeeds
    And the file "plans/2026/agenda.md" in "Documents" reads "Monday: budget"

  Scenario: creating a file needs no validation by default
    When the model creates the file "agenda.md" with "Monday: budget"
    Then the user is not asked to confirm anything
    And the file "agenda.md" in "Documents" reads "Monday: budget"

  Scenario: creating over an existing file is refused
    When the model creates the file "report.md" with "Draft"
    Then the call to "files.create" fails because "already exists"
    And the file "report.md" in "Documents" reads "Quarterly results"

  Scenario: an existing file is replaced when the model asks to overwrite it
    When the model overwrites the file "report.md" with "Final results"
    Then the call to "files.create" succeeds
    And the file "report.md" in "Documents" reads "Final results"

  Scenario: move a file
    When the model moves "notes/meeting.txt" to "archive/meeting.txt"
    Then the call to "files.move" succeeds
    And the user is not asked to confirm anything
    And "Documents" no longer contains "notes/meeting.txt"
    And the file "archive/meeting.txt" in "Documents" reads "Budget review on Monday"

  Scenario: move a folder
    When the model moves "notes" to "old-notes"
    Then the call to "files.move" succeeds
    And "Documents" no longer contains "notes"
    And the file "old-notes/meeting.txt" in "Documents" reads "Budget review on Monday"

  Scenario: moving onto an existing file is refused
    When the model moves "notes/meeting.txt" to "report.md"
    Then the call to "files.move" fails because "already exists"
    And the file "notes/meeting.txt" in "Documents" reads "Budget review on Monday"
    And the file "report.md" in "Documents" reads "Quarterly results"

  Scenario: deleting asks for confirmation by default and runs once approved
    Given "Documents" contains the empty folder "old"
    When the model deletes "report.md" and "old"
    Then the user is asked to confirm "files.delete" of "report.md" and "old"
    And the call to "files.delete" succeeds
    And "Documents" no longer contains "report.md"
    And "Documents" no longer contains "old"

  Scenario: a deletion refused by the user leaves the files
    Given the user refuses every validation
    When the model deletes "report.md"
    Then the call to "files.delete" is rejected
    And the file "report.md" in "Documents" reads "Quarterly results"

  Scenario: deleting a folder that is not empty is refused, and nothing is deleted
    When the model deletes "report.md" and "notes"
    Then the call to "files.delete" fails because "the folder is not empty"
    And the file "report.md" in "Documents" reads "Quarterly results"
    And the file "notes/meeting.txt" in "Documents" reads "Budget review on Monday"

  Scenario: a rule of the user overrides the default confirmation
    Given the user set "files.delete" to "auto"
    When the model deletes "report.md"
    Then the user is not asked to confirm anything
    And "Documents" no longer contains "report.md"

  Scenario: in a tainted conversation, creating a file asks for confirmation
    Given the conversation already contains external content
    When the model creates the file "agenda.md" with "Monday: budget"
    Then the user is asked to confirm "files.create" because the conversation contains external content
    And the file "agenda.md" in "Documents" reads "Monday: budget"

  Scenario Outline: <what> is refused
    Given a file "secret.txt" outside the allowed folders
    And the application's folders lie inside "Documents", with a configuration mentioning "budget"
    And "Documents" contains a link "shortcut.txt" to the file outside the allowed folders
    When the model <action>
    Then the call to "<tool>" fails because "<reason>"
    And the file "secret.txt" outside the allowed folders and the application's configuration are untouched

    Examples:
      | what                                           | action                                        | tool         | reason                                  |
      | creating in a protected zone                   | creates the file "Kleia/notes.txt" with "x"   | files.create | the path is in a protected zone         |
      | creating outside the allowed folders           | creates the file "{outside}/new.txt" with "x" | files.create | the path is outside the allowed folders |
      | overwriting through a link pointing outside    | overwrites the file "shortcut.txt" with "x"   | files.create | the path is outside the allowed folders |
      | moving into a protected zone                   | moves "report.md" to "Kleia/report.md"        | files.move   | the path is in a protected zone         |
      | moving out of the allowed folders              | moves "report.md" to "{outside}/report.md"    | files.move   | the path is outside the allowed folders |
      | moving the application's configuration         | moves "Kleia/config.yaml" to "config.yaml"    | files.move   | the path is in a protected zone         |
      | moving a file from outside the allowed folders | moves "{outside}/secret.txt" to "secret.txt"  | files.move   | the path is outside the allowed folders |
      | deleting the application's configuration       | deletes "Kleia/config.yaml"                   | files.delete | the path is in a protected zone         |
      | deleting a folder containing a protected zone  | deletes "."                                   | files.delete | the path is in a protected zone         |
      | deleting outside the allowed folders           | deletes "{outside}/secret.txt"                | files.delete | the path is outside the allowed folders |
      | deleting through a link pointing outside       | deletes "shortcut.txt"                        | files.delete | the path is outside the allowed folders |
