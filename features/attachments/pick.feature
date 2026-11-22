# language: en
@E17-4
Feature: Attach files from the composer
  The composer's "Attach files" button opens the native file dialog, with
  multiple selection, from Kleia's side: the WebView never supplies the
  paths. Once the dialog closes, the interface is told the names picked, to
  show them loading; then each file is registered on its own, in the order
  picked, as a dropped file is. A refused file gets the code of its refusal
  and the others are kept. The attachments already in the composer count
  toward the limits of the message, so the files past a limit are refused at
  attach time. Removing an attachment before sending frees it: its bytes
  are deleted once nothing holds or references them.

  Background:
    Given Kleia runs in a fresh application folder with a model that reads images

  Scenario: files picked in the native dialog are registered in the order picked
    Given the user's disk holds "notes.md" with plain text and "photo.png" with a PNG image
    When the user picks "notes.md, photo.png" in the native dialog
    Then the interface is told the names "notes.md, photo.png" once the dialog closes
    And the interface receives, in that order, the attachments:
      | name      | kind  | media type                |
      | notes.md  | text  | text/plain; charset=utf-8 |
      | photo.png | image | image/png                 |

  Scenario: a refused file is refused alone, with its code, and the others are kept
    Given the attachment settings allow 1 MB per file
    And the user's disk holds "photo.png" with a PNG image and "data.bin" with binary data
    And the user's disk holds "big.txt" with 2 MB of text
    When the user picks "photo.png, big.txt, data.bin" in the native dialog
    Then the picked files end, in that order, as:
      | name      | outcome                     |
      | photo.png | attached                    |
      | big.txt   | attachment.too_large        |
      | data.bin  | attachment.binary           |
    And only "photo.png" is stored

  Scenario: the attachments already in the composer count toward the number of files
    Given the attachment settings allow 2 files per message
    And the user registered "a.txt" holding plain text
    And the user's disk holds "b.png" with a PNG image and "c.md" with Go source code
    When the user picks "b.png, c.md" in the native dialog, with "a.txt" already attached
    Then the picked files end, in that order, as:
      | name  | outcome             |
      | b.png | attached            |
      | c.md  | attachment.too_many |
    And the refusal of "c.md" has the parameters:
      | count | 3 |
      | limit | 2 |

  Scenario: the files past the total size of a message are refused at attach time
    Given the attachment settings allow 3 MB per message
    And the user's disk holds "one.txt" with 2 MB of text
    And the user's disk holds "two.txt" with 2 MB of text
    When the user picks "one.txt, two.txt" in the native dialog
    Then the picked files end, in that order, as:
      | name    | outcome                      |
      | one.txt | attached                     |
      | two.txt | attachment.message_too_large |
    And the refusal of "two.txt" has the parameters:
      | size  | 4194304 |
      | limit | 3145728 |

  Scenario: a cancelled dialog attaches nothing
    When the user cancels the native dialog
    Then the interface receives no attachment and is told no names
    And no attachment is stored

  Scenario: removing an attachment before sending deletes its bytes
    Given the user registered "photo.png" holding a PNG image
    When the user removes "photo.png" from the composer
    Then the blob of "photo.png" is gone
    When the user sends "Look" with "photo.png"
    Then the send fails with the code "attachment.not_found" and the id of "photo.png"

  Scenario: removing one of two attachments with the same bytes keeps them for the other
    Given the user registered "photo.png" holding a PNG image and "copy.png" holding the same PNG image
    When the user removes "copy.png" from the composer
    Then the blob of "photo.png" is still stored
    When the user sends "" with "photo.png"
    Then the model receives only the image of "photo.png"

  Scenario: removing an attachment whose bytes an earlier message holds keeps them
    Given the user registered "photo.png" holding a PNG image
    And the user sent "First" with "photo.png"
    And the user registered "again.png" holding the same PNG image
    When the user removes "again.png" from the composer
    Then the blob of "photo.png" is still stored
