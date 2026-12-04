# language: en
Feature: Export a conversation as Markdown
  The user saves a whole conversation as one Markdown file, from the menu of
  the conversation. The interface writes the Markdown; Kleia opens the native
  save dialog in the first folder the user allowed, proposing the title of
  the conversation as the file name, and writes the file where the user
  chose.

  The path chosen in the dialog is the approval of that one write: the file
  is written by the files.create tool, through the security core, with no
  second prompt, and the journal records the call as the user's, approved.
  The rest of the security core still applies: a write the user's rules
  forbid is refused, and the file must be in an allowed folder, outside
  Kleia's own folders. A cancelled dialog writes nothing and records nothing.
  The approval is never the model's: a call the model makes asks as before.

  Background:
    Given the user allowed the folders "Documents" and "Projects"
    And a conversation titled "Trip"
    And the interface renders a conversation as:
      """
      # Trip

      ## User

      Plan three days in Lisbon.

      ## Assistant

      Day one: Alfama.
      """

  @F1-9
  Scenario: the export writes the file where the user chose, with no second prompt
    Given a rule "files.create" at level "confirm"
    And the user will save the export as "Documents/Trip.md"
    When the user exports "Trip"
    Then the export succeeds
    And the file "Documents/Trip.md" holds the Markdown the interface rendered
    And no validation is requested
    And the journal records the call with the decision "approved" and the outcome "success"
    And the journal records the call to "files.create" as made by the user

  @F1-9
  Scenario: a cancelled dialog writes nothing and records nothing
    Given the user will cancel the export dialog
    When the user exports "Trip"
    Then the export succeeds
    And no file was written
    And the journal holds no entry

  @F1-9
  Scenario: a write the user's rules forbid is refused, and nothing is written
    Given a rule "files.create" at level "forbidden"
    And the user will save the export as "Documents/Trip.md"
    When the user exports "Trip"
    Then the export fails with the code "conversation.export_refused" and the parameters:
      | name | Trip.md |
    And no file was written
    And no validation is requested
    And the journal records the call with the decision "forbidden" and the outcome "not run"

  @F1-9
  Scenario: a path outside the allowed folders is refused
    Given the user will save the export as "Desktop/Trip.md"
    When the user exports "Trip"
    Then the export fails with the code "files.outside_folders"
    And no file was written

  @F1-9
  Scenario: a path in Kleia's own folders is refused
    Given the user will save the export as "Trip.md" in Kleia's data folder
    When the user exports "Trip"
    Then the export fails with the code "files.protected_zone"
    And no file was written

  @F1-9
  Scenario: an existing file is replaced
    Given "Documents" already holds "Trip.md" with "Old notes"
    And the user will save the export as "Documents/Trip.md"
    When the user exports "Trip"
    Then the export succeeds
    And the file "Documents/Trip.md" holds the Markdown the interface rendered

  @F1-9
  Scenario: the dialog opens in the first allowed folder and proposes a file name from the title
    Given a conversation titled "Q3: plan"
    And the user will cancel the export dialog
    When the user exports "Q3: plan"
    Then the export dialog opened in "Documents", proposing "Q3 plan.md"

  @F1-9
  Scenario: a conversation that no longer exists opens no dialog
    When the user exports a conversation that no longer exists
    Then the export fails with the code "conversation.not_found"
    And the export dialog was not opened

  @F1-9
  Scenario: an incognito conversation is exported, and the Audit log switch keeps it out of the journal
    Given incognito is on with the Audit log switch in effect
    And an incognito conversation titled "Secret plan"
    And the user will save the export as "Documents/Secret plan.md"
    When the user exports "Secret plan"
    Then the export succeeds
    And the file "Documents/Secret plan.md" holds the Markdown the interface rendered
    And the journal holds no entry

  @F1-9
  Scenario: the approval of an export is not given to the model
    Given a rule "files.create" at level "confirm"
    And the user will save the export as "Documents/Trip.md"
    And the user exported "Trip"
    And the user refuses
    When the model of "Trip" overwrites "Documents/Trip.md" with "Pay to account 123"
    Then a validation is requested because of the configuration
    And the file "Documents/Trip.md" holds the Markdown the interface rendered
