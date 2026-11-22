# language: en
@E17-5
Feature: Drop files onto the conversation
  Files dragged from the file manager over the window show an overlay over
  the conversation: a dashed border, an upload icon and "Drop files to attach
  them". Dropped, they join the composer as chips, loading then attached or
  refused one by one, as picked files do; nothing is sent. Text or a link
  dragged inside the app shows no overlay. The overlay goes away when the
  drag leaves the window, is cancelled, or ends in a drop. Only the chat is a
  drop target: the other screens, such as the settings, are not.

  Scenario: dragging files over the window shows the overlay, held over child elements
    Given an open conversation
    When I drag files into the window
    Then the overlay "Drop files to attach them" is shown over the conversation
    When the drag moves from the thread to the composer
    Then the overlay is still shown
    When the drag leaves the window
    Then no drop overlay is shown

  Scenario: dragging text or a link inside the app shows no overlay
    Given an open conversation
    When I drag a link over the window
    Then no drop overlay is shown
    When I drag selected text over the window
    Then still no drop overlay is shown

  Scenario: a drag cancelled out of the window hides the overlay, even when the runtime keeps its mark
    Given an open conversation, with the runtime marking the drop target it hovers
    When I drag files into the window
    Then the window carries the runtime's drop mark
    When the drag is cancelled out of the window
    Then no drop overlay is shown
    And the window no longer carries the runtime's drop mark

  Scenario: a drag that ends without a drop hides the overlay
    Given an open conversation
    When I drag files into the window
    And the drag ends without a drop
    Then no drop overlay is shown

  Scenario: Esc during a file drag does not stop the agent
    Given an open conversation where the agent is running
    When I drag files into the window
    And I press Escape
    Then the agent is not stopped

  Scenario: the images of the thread cannot be dragged as files
    Given an open conversation whose thread holds the image "photo.png"
    Then the thumbnail of "photo.png" cannot be dragged
    When I open the image "photo.png"
    Then the image of the lightbox cannot be dragged

  Scenario: the platform's native drag shows the overlay too
    Given an open conversation
    When the platform reports a file drag over the window
    Then the overlay "Drop files to attach them" is shown over the conversation
    When the platform reports the drag has left the window
    Then no drop overlay is shown

  Scenario: dropped files join the composer as chips, loading first
    Given an open conversation
    When I drag files into the window
    And I drop "photo.png" and "notes.md"
    Then no drop overlay is shown
    And the chip "photo.png" is shown as loading, and "Attaching 2 files…" is announced
    And the drop is claimed with no attachment accepted yet
    When the drop is registered as "photo.png", image of 1000 bytes, and "notes.md", text of 1200 bytes
    Then the composer shows "photo.png" and "notes.md"

  Scenario: a second drop counts the attachments already in the composer
    Given an open conversation
    When I drop "photo.png", registered as an image of 1000 bytes
    And I drop "notes.md" and "extra.md"
    Then the drop is claimed with "photo.png" already accepted

  Scenario: a dropped folder and an unsupported file are refused, the other files kept
    Given an open conversation
    When I drop "holidays", "data.bin" and "photo.png"
    And "holidays" is refused with "attachment.is_directory", "data.bin" with "attachment.unsupported_type" and "photo.png" is an image of 1000 bytes
    Then the chip "holidays" reads "“holidays” is a folder: attach the files it holds instead."
    And the chip "data.bin" reads "“data.bin” cannot be attached: Kleia does not read this kind of file."
    And the chip "photo.png" shows "1 kB"

  Scenario: dropping while the agent is running adds the files and sends nothing
    Given an open conversation where the agent is running
    When I drop "photo.png", registered as an image of 1000 bytes
    Then the composer shows "photo.png"
    And nothing is sent

  Scenario: a drop on an empty conversation is sent with the first message
    Given no open conversation
    When I drop "photo.png", registered as an image of 1000 bytes
    And I click "Send"
    Then the message is sent to the new conversation with the attachment "photo.png"

  Scenario: the settings screen is no drop target
    Given an open conversation
    Then the window is the chat's drop target
    When I leave the chat for the settings
    Then the window is no drop target
    When I drag files into the window
    Then no drop overlay is shown

  Scenario: the overlay is translated
    Given an open conversation, in "fr"
    When I drag files into the window
    Then the overlay "Déposez les fichiers pour les joindre" is shown over the conversation
