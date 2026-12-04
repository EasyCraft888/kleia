# language: en
@E26-4
Feature: Conversation panel
  The conversation panel shows, in tabs, the files of the active
  conversation, its search scope, its permissions and its settings. The
  last tab used is remembered. A conversation can only be stricter than the
  user's permissions; what differs from the user's current defaults is
  marked.

  Background:
    Given the conversation "c1"

  Scenario: the panel has four tabs and remembers the last one
    When I open the conversation panel
    Then the tabs "Files", "Sources", "Permissions" and "Settings" are shown
    When I choose the tab "Permissions"
    And I close and open the conversation panel again
    Then the tab "Permissions" is selected

  Scenario: without an active conversation the panel says so
    When I open the conversation panel without a conversation
    Then the panel shows "Open or start a conversation to see its files, sources, permissions and settings."

  Scenario: the files written, then the attachments
    Given the conversation wrote "/Users/me/Documents/report.md" and "/Users/me/Documents/old.txt", which no longer exists
    And the conversation has the attachment "invoice.pdf" of 2048 bytes
    When I open the conversation panel on the tab "Files"
    Then the section "Files written" lists "report.md" and "old.txt"
    And "old.txt" is shown as missing and cannot be opened
    And the section "Attachments" lists "invoice.pdf" with "2 kB"
    When I click the file "report.md"
    Then the preview of "/Users/me/Documents/report.md" is opened

  Scenario: a conversation without files says so
    When I open the conversation panel on the tab "Files"
    Then the panel shows "The assistant has not created, changed or moved any file in this conversation."
    And the panel shows "No file is attached to this conversation."

  Scenario: choose the search scope, then go back to the default
    Given the scopes "Everything", the default, and "Project"
    When I open the conversation panel on the tab "Sources"
    Then the scope picker offers "Use my default (Everything)", "Everything" and "Project"
    When I choose the scope "Project"
    Then the scope of "c1" is saved as "s-project"
    When I choose the scope "Use my default (Everything)"
    Then the scope of "c1" is saved as ""

  Scenario: a deleted scope falls back to the default
    Given the scopes "Everything", the default, and "Project"
    And the conversation chose a scope deleted since
    When I open the conversation panel on the tab "Sources"
    Then the panel shows "The scope chosen for this conversation was deleted: your default scope applies."
    And the scope picker shows "Use my default (Everything)"

  Scenario: the tools by module with their level
    Given the tools of the conversation
      | tool         | level     | default   | allowed                 |
      | ask_user     | auto      | auto      | auto,confirm,forbidden  |
      | email.send   | forbidden | forbidden | forbidden               |
      | files.delete | confirm   | confirm   | confirm,forbidden       |
      | notes.delete | forbidden | auto      | auto,confirm,forbidden  |
    When I open the conversation panel on the tab "Permissions"
    Then "files.delete" is listed under "Files" at "Ask"
    And "ask_user" is listed under "General" at "Automatic"
    And "notes.delete" is marked "Your default: Automatic"
    And "files.delete" is not marked
    And for "email.send" the levels "Automatic" and "Ask" cannot be chosen
    When I set "files.delete" to "Forbidden"
    Then "files.delete" of "c1" is saved at "forbidden"
    When I reset to my defaults
    Then the permissions of "c1" are reset

  Scenario: a looser level is refused with its message
    Given the tools of the conversation
      | tool         | level   | default | allowed           |
      | files.delete | confirm | confirm | confirm,forbidden |
    And the backend refuses the level with the code "settings.above_ceiling" for the rule "files.delete"
    When I open the conversation panel on the tab "Permissions"
    And I set "files.delete" to "Forbidden"
    Then the error "The rule “files.delete” would make “files.delete” looser than your permissions: a conversation can only restrict them." is shown

  @E27-5
  Scenario: the dedicated "even when contaminated" permissions are listed apart, added and revoked
    Given the tools of the conversation
      | tool         | level     | default   | allowed                | once-only |
      | email.send   | forbidden | forbidden | forbidden              | no        |
      | files.write  | auto      | auto      | auto,confirm,forbidden | no        |
      | mail.send    | confirm   | confirm   | confirm,forbidden      | yes       |
      | notes.create | confirm   | confirm   | confirm,forbidden      | no        |
    And the conversation trusts "notes.create" even when contaminated
    When I open the conversation panel on the tab "Permissions"
    Then the section "Even when contaminated" lists "notes.create"
    And the tools offered for a dedicated permission are "files.write"
    When I pick "files.write" and click "Add"
    Then the dedicated permissions of "c1" are saved as "notes.create, files.write"
    When I click "Revoke notes.create"
    Then only "files.write" is left in the dedicated permissions of "c1"

  Scenario: the instructions of the conversation are saved
    Given the instructions of the conversation are "Be brief."
    When I open the conversation panel on the tab "Settings"
    Then the instructions read "Be brief."
    And the panel shows "Added to the assistant’s instructions from the next message."
    When I replace the instructions with "Answer in French." and save
    Then the instructions of "c1" are saved as "Answer in French."
    And the panel shows "Saved."

  Scenario: an incognito conversation shows the same tabs
    Given the incognito conversation "i1"
    When I open the conversation panel on the tab "Settings"
    Then the tabs "Files", "Sources", "Permissions" and "Settings" are shown
    When I replace the instructions with "Draft only." and save
    Then the instructions of "i1" are saved as "Draft only."

  Scenario: the panel is translated
    When I open the conversation panel in "fr"
    Then the tabs "Fichiers", "Sources", "Permissions" and "Réglages" are shown
