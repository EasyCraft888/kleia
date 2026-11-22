# language: en
@E17-5
Feature: Drop files onto the conversation
  The user drops files from the file manager onto the chat: Kleia receives
  the drop natively, with the real paths and the drop target the interface
  marked under the pointer. Only the chat screen marks itself as a drop
  target; a drop anywhere else is ignored. The paths stay on Kleia's side:
  the interface is told the names of the files of the drop, to show them
  loading, then claims the drop by its handle, once; each file is
  registered on its own, in order, as a picked file is. A folder is refused
  with its code and the other files are kept; the limits of the message
  count the attachments already in the composer.

  Background:
    Given Kleia runs in a fresh application folder with a model that reads images

  Scenario: files dropped on the chat are registered in the order dropped
    Given the user's disk holds "notes.md" with plain text and "photo.png" with a PNG image
    When the user drops "notes.md, photo.png" on the chat
    Then the interface is told the names "notes.md, photo.png" of the drop
    And nothing is registered before the interface claims the drop
    When the interface claims the drop
    Then the interface receives, in that order, the attachments:
      | name      | kind  | media type                |
      | notes.md  | text  | text/plain; charset=utf-8 |
      | photo.png | image | image/png                 |

  Scenario: a dropped folder is refused alone, and the other files are kept
    Given the user's disk holds the file "photo.png" with a PNG image
    And the user's disk holds the folder "holidays"
    When the user drops "holidays, photo.png" on the chat
    And the interface claims the drop
    Then the picked files end, in that order, as:
      | name      | outcome                 |
      | holidays  | attachment.is_directory |
      | photo.png | attached                |
    And the refusal of "holidays" has the parameters:
      | name | holidays |

  Scenario: the limits count the attachments already in the composer
    Given the attachment settings allow 2 files per message
    And the user registered "a.txt" holding plain text
    And the user's disk holds "b.png" with a PNG image and "c.md" with Go source code
    When the user drops "b.png, c.md" on the chat
    And the interface claims the drop, with "a.txt" already attached
    Then the picked files end, in that order, as:
      | name  | outcome             |
      | b.png | attached            |
      | c.md  | attachment.too_many |

  Scenario: unsupported types are refused as when picking
    Given the user's disk holds "photo.png" with a PNG image and "data.bin" with binary data
    When the user drops "data.bin, photo.png" on the chat
    And the interface claims the drop
    Then the picked files end, in that order, as:
      | name      | outcome           |
      | data.bin  | attachment.binary |
      | photo.png | attached          |

  Scenario: a drop is claimed once
    Given the user's disk holds the file "photo.png" with a PNG image
    When the user drops "photo.png" on the chat
    And the interface claims the drop
    And the interface claims the drop again
    Then the interface receives no attachment
    And only "photo.png" is stored

  Scenario Outline: a drop outside the chat is ignored
    Given the user's disk holds the file "photo.png" with a PNG image
    When the user drops "photo.png" on <place>
    Then the interface is told nothing of the drop
    And no attachment is stored

    Examples:
      | place                                   |
      | the settings screen, which marks no target |
      | an element marked as another target     |
