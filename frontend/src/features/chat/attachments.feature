# language: en
@E17-4
Feature: Attach files from the composer
  The "Attach files" button of the composer opens the native file dialog,
  with multiple selection. Each file appears above the text field as a chip:
  a thumbnail for an image, an icon for its kind otherwise, its name cut in
  the middle, its size and a "Remove" button. A chip shows loading while its
  file is registered, and the message of its error code when it is refused;
  the other files are kept. A chip warns when the file cannot be sent as
  things stand (the selected model cannot read it, or Kleia cannot send its
  kind yet), and sending is blocked until it is removed or the model changed.

  Scenario: the button opens the native dialog, from the keyboard
    Given an open conversation whose model reads images
    When I move the focus from the message field with Tab
    Then the focus is on the "Attach files" button
    When I press Enter
    Then the native file dialog opens, with no attachment accepted yet

  Scenario: each picked file appears as a chip above the text field
    Given an open conversation whose model reads images
    When I attach "holiday-in-the-mountains-with-the-whole-family.jpg", image of 2400000 bytes, and "notes.md", text of 1200 bytes
    Then the chip "holiday-in-the-mountains-with-the-whole-family.jpg" shows a thumbnail from the attachment route, the name "holiday-in-th…ole-family.jpg" and "2.4 MB"
    And the chip "notes.md" shows the icon of the kind "text", the name "notes.md" and "1.2 kB"
    And each chip has a "Remove" button named after its file

  Scenario: a chip shows loading while its file is registered
    Given an open conversation whose model reads images
    When I pick "photo.png" and the dialog closes
    Then the chip "photo.png" is shown as loading, and "Attaching 1 file…" is announced
    And "Send" is disabled
    And the "Attach files" button is disabled until the files are registered
    When "photo.png" is registered as an image of 1000 bytes
    Then the chip "photo.png" shows "1 kB"

  Scenario: a refused file shows the message of its code, and the others are kept
    Given an open conversation whose model reads images
    When I attach "photo.png", image of 1000 bytes, and "huge.png", refused with "attachment.too_large"
    Then the chip "huge.png" reads "“huge.png” is too large to attach (limit: 32 MB per file)."
    And the chip "photo.png" shows "1 kB"

  Scenario: Send is enabled with attachments and no text, and sending clears the chips
    Given an open conversation whose model reads images
    When I attach "photo.png", image of 1000 bytes
    Then "Send" is enabled
    When I click "Send"
    Then the message is sent with no text and the attachment "photo.png"
    And the composer shows no attachment

  Scenario: a refused send keeps the attachments
    Given an open conversation whose model reads images
    When I attach "photo.png", image of 1000 bytes
    And I click "Send", and the send is refused with "attachment.not_found"
    Then the message "This attachment is no longer stored." is shown
    And the chip "photo.png" shows "1 kB"
    And "photo.png" is not freed

  Scenario: Remove frees the file, from the keyboard
    Given an open conversation whose model reads images
    When I attach "photo.png", image of 1000 bytes, and "notes.md", text of 1200 bytes
    And I press Enter on "Remove photo.png"
    Then "photo.png" is freed
    And the composer shows only "notes.md"
    And the focus is on the "Attach files" button

  Scenario: a model that cannot read images blocks sending until the chip is removed
    Given an open conversation whose model reads no images
    When I attach "photo.png", image of 1000 bytes
    Then the chip "photo.png" warns "This model can't read images"
    And "Send" is disabled
    When I press Enter on "Remove photo.png"
    Then "Send" is disabled only for the empty message

  Scenario: changing the model lifts the warning
    Given an open conversation whose model reads no images
    When I attach "photo.png", image of 1000 bytes
    Then the chip "photo.png" warns "This model can't read images"
    When the conversation switches to a model that reads images
    Then the chip "photo.png" has no warning
    And "Send" is enabled

  Scenario: a kind Kleia cannot send yet blocks sending
    Given an open conversation whose model reads images
    When I attach "letter.docx", office of 1200 bytes
    Then the chip "letter.docx" warns "This file type can't be sent yet"
    And "Send" is disabled

  Scenario: the attachments are translated
    Given an open conversation whose model reads no images, in "fr"
    When I attach "photo.png", image of 1000 bytes, and "letter.docx", office of 1200 bytes
    Then the "Joindre des fichiers" button is shown
    And the chip "photo.png" warns "Ce modèle ne lit pas les images"
    And the chip "letter.docx" warns "Ce type de fichier ne peut pas encore être envoyé" as well
    And each chip has a "Retirer" button named after its file

  Scenario: the attachments do not follow the user into another conversation
    Given an open conversation whose model reads images
    When I attach "photo.png", image of 1000 bytes
    And I open another conversation
    Then "photo.png" is freed
    And the composer shows no attachment

  Scenario: leaving the chat frees the attachments
    Given an open conversation whose model reads images
    When I attach "photo.png", image of 1000 bytes
    And I leave the chat for the settings
    Then "photo.png" is freed

  Scenario: the first message keeps its attachments when it creates the conversation
    Given no open conversation, with a model that reads images
    When I attach "photo.png", image of 1000 bytes
    And I click "Send"
    Then the message is sent to the new conversation with no text and the attachment "photo.png"
    And "photo.png" is not freed
    And the composer shows no attachment
