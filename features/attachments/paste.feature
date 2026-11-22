# language: en
@E17-6
Feature: Paste attachments from the clipboard
  The composer reads the clipboard only on the user's paste gesture, from
  the paste event: Kleia never reads the clipboard itself. A pasted image,
  a file copied in the file manager or a long text reach Kleia as bytes the
  interface names ("Pasted image 14:05.png", "Pasted text.txt"); the
  content decides their media type and kind, never the name or the type
  the clipboard declares. Each paste is checked against the attachments the
  composer already holds, as picked or dropped files are, and gets its own
  outcome: attached, or the code of its refusal. The length above which a
  pasted text becomes a text file is a setting the composer reads, with the
size limits it checks before reading a pasted file.

  Scenario: a pasted image is attached under the name the interface gives it
    Given Kleia runs in a fresh application folder with a model that reads images
    When the interface pastes "Pasted image 14:05.png" holding a PNG image
    Then the paste ends as "attached"
    And the interface receives, in that order, the attachments:
      | name                   | kind  | media type |
      | Pasted image 14:05.png | image | image/png  |

  Scenario: a long pasted text is attached as a text file
    Given Kleia runs in a fresh application folder with a model that reads images
    When the interface pastes "Pasted text.txt" holding plain text
    Then the interface receives, in that order, the attachments:
      | name            | kind | media type                |
      | Pasted text.txt | text | text/plain; charset=utf-8 |

  Scenario: a paste counts the attachments already in the composer toward the number of files
    Given Kleia runs in a fresh application folder with a model that reads images
    And the attachment settings allow 2 files per message
    And the user registered "a.txt" holding plain text
    When the interface pastes "Pasted image 14:05.png" holding a PNG image, with "a.txt" already attached
    Then the paste ends as "attached"
    When the interface pastes "Pasted text.txt" holding plain text, with "a.txt" and "Pasted image 14:05.png" already attached
    Then the paste ends as "attachment.too_many"
    And the refusal of "Pasted text.txt" has the parameters:
      | count | 3 |
      | limit | 2 |
    And Kleia stores 2 attachments

  Scenario: a paste counts the attachments already in the composer toward the total size
    Given Kleia runs in a fresh application folder with a model that reads images
    And the attachment settings allow 3 MB per message
    And the user registered "one.txt" holding 2 MB of text
    When the interface pastes "Pasted text.txt" holding 2 MB of text, with "one.txt" already attached
    Then the paste ends as "attachment.message_too_large"
    And the refusal of "Pasted text.txt" has the parameters:
      | size  | 4194304 |
      | limit | 3145728 |

  Scenario: pasted bytes Kleia cannot read are refused in their outcome, and nothing is stored
    Given Kleia runs in a fresh application folder with a model that reads images
    When the interface pastes "Pasted image 14:05.png" holding binary data
    Then the paste ends as "attachment.binary"
    And no attachment is stored

  Scenario: the composer is told the length above which a pasted text is attached, and the size limits
    Given Kleia runs in a fresh application folder with a model that reads images
    Then the composer attaches a pasted text longer than 5000 characters
    And the composer reads no pasted file over 32 MB, nor over 64 MB for a message
    Given the attachment settings allow 1 MB per file
    Then the composer reads no pasted file over 1 MB, nor over 64 MB for a message
    Given the attachment settings attach a pasted text longer than 800 characters
    Then the composer attaches a pasted text longer than 800 characters

  Scenario: the length above which a pasted text is attached is a setting, of 5,000 characters by default
    Given Kleia's folders are in a fresh application folder
    And the settings file says nothing about attachments
    Then a pasted text is attached above 5000 characters
    Given the settings file attaches a pasted text above 800 characters
    Then a pasted text is attached above 800 characters
