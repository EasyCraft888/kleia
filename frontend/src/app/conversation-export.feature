# language: en
Feature: Export a conversation as Markdown
  "Export", in the menu of a conversation of the list, saves the whole
  conversation as one Markdown file, where the user chooses in the save
  dialog. The file starts with the title of the conversation, then has a
  heading per turn, "User" or "Assistant", with, in the order they happened:
  the text of the messages, as written; one line per action of the
  assistant, as the thread reads it; one line per attachment, by its name;
  a line for an answer that failed. The blocks are one blank line apart,
  and the file ends with a line break.

  What the model or a file named (the title, the object of an action, the
  name of an attachment) reads in the file as the plain text it is, never as
  a heading, a link or markup. The save dialog is the only question: a write
  Kleia refuses says why, a cancelled dialog says nothing.

  Background:
    Given the conversation "Lisbon trip", in which I asked "Plan three days in Lisbon." with the attachment "report.pdf"
    And the assistant wrote "Let me send the plan.", sent the email "Q3 quote", then wrote "Done, Claire has it."
    And I then asked "Which hotel?"
    And the answer failed with the error code "model.failed"

  @F1-9
  Scenario: Export saves the whole conversation as Markdown
    When I choose "Export" in the menu of the conversation
    Then the conversation is exported under the name "Lisbon trip", as these blocks, one blank line apart:
      | block                                    |
      | # Lisbon trip                            |
      | ## User                                  |
      | Plan three days in Lisbon.               |
      | - Attachment\: report\.pdf               |
      | ## Assistant                             |
      | Let me send the plan.                    |
      | - Sent email · Q3 quote                  |
      | Done, Claire has it.                     |
      | ## User                                  |
      | Which hotel?                             |
      | ## Assistant                             |
      | > The model provider returned an error\. |
    And no notice is shown

  @F1-9
  Scenario Outline: what the model or a file named reads as plain text in the file
    Given the <part> is "<text>"
    When I choose "Export" in the menu of the conversation
    Then the exported file has the line "<line>"

    Examples:
      | part                       | text                     | line                                                    |
      | title of the conversation  | <b>[x](http://a)</b>     | # \<b\>\[x\]\(http\:\/\/a\)\<\/b\>                      |
      | email the assistant sent   | <b>[x](http://a)</b>     | - Sent email · \<b\>\[x\]\(http\:\/\/a\)\<\/b\>         |
      | name of the attachment     | <b>[x](http://a)</b>.pdf | - Attachment\: \<b\>\[x\]\(http\:\/\/a\)\<\/b\>\.pdf    |

  @F1-9
  Scenario: an export Kleia refuses says why
    Given writing "Lisbon trip.md" is refused by my permission rules
    When I choose "Export" in the menu of the conversation
    Then the notice "Your permission rules do not allow writing Lisbon trip.md." is shown

  @F1-9
  Scenario: a cancelled save dialog says nothing
    Given I will cancel the save dialog
    When I choose "Export" in the menu of the conversation
    Then the conversation is exported once
    And no notice is shown

  @F1-9
  Scenario: the headings follow the language of the interface
    Given the interface is in French
    When I choose "Exporter" in the menu of the conversation
    Then the exported file has the line "## Utilisateur"
    And the exported file has the line "## Assistante"
