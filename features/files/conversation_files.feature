# language: en
@E26-7
Feature: Files of a conversation
  The core lists the files a conversation produced or received, for the
  Files tab of the conversation panel: the paths its successful files.create
  and files.move calls wrote, newest first and once each, each with whether
  it still exists within the allowed folders, then the files the user
  attached to it. The list is derived from the stored messages.

  Background:
    Given the user allowed the folder "Documents"

  Scenario: created and moved files are listed newest first
    Given the model creates the file "report.md" with "Quarterly results"
    And the model creates the file "draft.txt" with "Ideas"
    And the model moves "draft.txt" to "archive/ideas.txt"
    When the interface lists the files of the conversation
    Then the files listed are "archive/ideas.txt", "draft.txt" and "report.md"
    And "archive/ideas.txt" is listed as existing
    And "report.md" is listed as existing
    And "draft.txt" is listed as missing

  Scenario: a failed or refused call is not listed
    Given "Documents" contains the file "report.md" with "Quarterly results"
    And the model creates the file "report.md" with "Overwritten"
    And the user set "files.create" to "confirm"
    And the user refuses every validation
    And the model creates the file "refused.md" with "No"
    When the interface lists the files of the conversation
    Then no file is listed

  Scenario: a file written several times is listed once, at its newest write
    Given the model creates the file "report.md" with "Draft"
    And the model creates the file "agenda.md" with "Monday"
    And the model overwrites the file "report.md" with "Final"
    When the interface lists the files of the conversation
    Then the files listed are "report.md" and "agenda.md"

  Scenario: a deleted file is reported missing
    Given the model creates the file "report.md" with "Quarterly results"
    And the user deletes "report.md" from the disk
    When the interface lists the files of the conversation
    Then "report.md" is listed as missing

  Scenario: a file outside the allowed folders now is reported missing
    Given the model creates the file "report.md" with "Quarterly results"
    And the user removes every allowed folder
    When the interface lists the files of the conversation
    Then "report.md" is listed as missing

  Scenario: the attachments are listed with their name, type and size
    Given the user attached "budget.pdf" of type "application/pdf" and 2048 bytes
    And the user attached "photo.png" of type "image/png" and 512 bytes
    And the user attached "budget.pdf" of type "application/pdf" and 2048 bytes
    When the interface lists the files of the conversation
    Then the attachments listed are:
      | name       | type            | size |
      | budget.pdf | application/pdf | 2048 |
      | photo.png  | image/png       | 512  |

  Scenario: an unknown conversation returns an error code
    When the interface lists the files of the conversation "unknown"
    Then the files listing fails with the error code "conversation.not_found"
