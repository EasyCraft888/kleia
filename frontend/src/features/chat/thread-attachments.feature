# language: en
@E17-7
Feature: Attachments in the thread
  A user turn shows its attachments above its text: the images as a grid
  of thumbnails, the other files as cards with the icon of their kind, their
  name, their size, and their page count or duration when known. A
  thumbnail opens the image in a lightbox, with its name and previous /
  next among the images of the message; Esc closes the lightbox and never
  stops the agent. A card offers "Open" (a copy, in the default
  application) and "Save as…"; a Markdown file also offers "Read", which
  renders it in the app through the shared reader, with its source one
  click away. The bytes come only from Kleia's local asset route. An attachment whose bytes are gone reads "File no longer
  available", and cannot be opened or saved.

  Scenario: a reopened conversation shows the attachments of a turn above its text
    Given a reopened conversation whose turn "Compare them" holds "photo.png", "holiday.jpg" and "report.pdf"
    Then the turn "Compare them" shows its attachments above its text
    And the images "photo.png" and "holiday.jpg" are thumbnails from the attachment route, loaded lazily
    And the thumbnail buttons are named "Open image photo.png" and "Open image holiday.jpg"
    And the file "report.pdf" is a card with the icon of the kind "pdf", its name and "1.2 kB"
    And the buttons of the card "report.pdf" are named "Open report.pdf" and "Save as… report.pdf"

  Scenario: a card shows the page count or the duration when known
    Given a reopened conversation whose turn "Listen" holds "report.pdf" of 12 pages and "talk.mp3" of 185 seconds
    Then the card "report.pdf" reads "12 pages"
    And the card "talk.mp3" reads "3:05"

  Scenario: a thumbnail opens the image in the lightbox, with previous and next among the images
    Given a reopened conversation whose turn "Compare them" holds "photo.png", "holiday.jpg" and "report.pdf"
    When I click the thumbnail "photo.png"
    Then the lightbox shows the full image "photo.png", from the attachment route, with its name
    And "photo.png, 1 of 2" is announced
    When I click "Next image"
    Then the lightbox shows "holiday.jpg"
    And the position "holiday.jpg, 2 of 2" is announced
    When I go back with "Previous image"
    Then the lightbox is back on "photo.png"
    When I press the Right arrow key
    Then the lightbox has moved to "holiday.jpg"
    When I press the Left arrow key
    Then the lightbox has moved back to "photo.png"

  Scenario: Esc closes the lightbox and does not stop the agent
    Given a reopened conversation whose turn "Compare them" holds "photo.png", "holiday.jpg" and "report.pdf", while the agent runs
    When I click the thumbnail "photo.png"
    And I press Escape
    Then the lightbox is closed
    And the agent was not stopped
    When I press Escape again
    Then the agent is stopped

  Scenario: Open and Save as act on the file of the card
    Given a reopened conversation whose turn "Compare them" holds "photo.png", "holiday.jpg" and "report.pdf"
    When I click "Open" on the card "report.pdf"
    Then Kleia is asked to open "report.pdf" of this conversation
    When I choose "Save as…" on the card "report.pdf"
    Then Kleia is asked to save "report.pdf" of this conversation

  Scenario: a Markdown file is read in the app, rendered
    Given a reopened conversation whose turn "Summarise it" holds the Markdown file "plan.md" reading "Plant the **roses** first."
    When I click "Read" on the card "plan.md"
    Then the reader "plan.md" shows "roses" in bold, read from the attachment route
    When I switch the reader to "Source"
    Then the reader "plan.md" shows the source "Plant the **roses** first."

  Scenario: Escape in the reader's find bar closes the bar, not the reader
    Given a reopened conversation whose turn "Summarise it" holds the Markdown file "plan.md" reading "Plant the **roses** first."
    When I click "Read" on the card "plan.md"
    And I search the reader for "roses" and press Escape
    Then the find bar is closed and the reader "plan.md" is still open

  Scenario: a failed action shows the message of its code
    Given a reopened conversation whose turn "Compare them" holds "photo.png", "holiday.jpg" and "report.pdf"
    And opening a file fails with "attachment.open_failed" for "report.pdf"
    When I click "Open" on the card "report.pdf"
    Then the alert "“report.pdf” couldn’t be opened. Check that an application on this computer opens this kind of file." is shown

  Scenario: an attachment whose bytes are gone reads "File no longer available"
    Given a reopened conversation whose turn "Look" holds "photo.png" and "report.pdf", no longer stored
    Then the thumbnail "photo.png" is replaced by "File no longer available"
    And the card "report.pdf" reads "File no longer available"
    And "Open" and "Save as…" are disabled on the card "report.pdf"

  Scenario: a thumbnail whose image does not load reads "File no longer available"
    Given a reopened conversation whose turn "Compare them" holds "photo.png", "holiday.jpg" and "report.pdf"
    When the image of "photo.png" fails to load
    Then the thumbnail "photo.png" is replaced by "File no longer available"

  Scenario: the attachments of the thread are translated
    Given a reopened conversation whose turn "Look" holds "photo.png" and "report.pdf", no longer stored, in "fr"
    Then the thumbnail "photo.png" is replaced by "Fichier indisponible"
    And the card "report.pdf" reads "Fichier indisponible"
    And the card "report.pdf" offers "Ouvrir" and "Enregistrer sous…"
