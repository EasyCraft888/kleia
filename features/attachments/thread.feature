# language: en
@E17-7
Feature: Attachments in the thread
  A sent attachment stays visible in the conversation and can be opened
  again. When a conversation opens, Kleia tells the interface which
  attachments still have their bytes. "Open" copies an attachment, under
  its original name, to a temporary folder of the session, and opens the
  copy with the system's default application; a name whose extension does
  not match the detected type gets the type's own, so opening never runs a
  script. A copy goes with its blob, all of them when the app quits, and
  those a crashed session left are deleted at the next start. "Save as…"
  asks where to save it in the native dialog, with the original name
  proposed, and writes the bytes there; never in Kleia's own folders. An id
  is looked up in the conversation it is opened from, or among the
  attachments registered for the message being written; otherwise, or when
  its bytes are gone, it is not found.

  Background:
    Given Kleia runs in a fresh application folder with a model that reads images

  Scenario: a reopened conversation tells which attachments are still available
    Given the user registered "photo.png" holding a PNG image and "holiday.jpg" holding a JPEG image
    And the user sent "Look" with "photo.png"
    And the user sent "And this one" with "holiday.jpg"
    And the blob of "holiday.jpg" is removed from the store
    When Kleia restarts and the interface opens the conversation
    Then the attachment "photo.png" is shown as available
    And the attachment "holiday.jpg" is shown as no longer available

  Scenario: Open copies the attachment under its original name and opens it with the default application
    Given the user registered "holiday.jpg" holding a JPEG image
    And the user sent "Keep it" with "holiday.jpg"
    When the user opens "holiday.jpg" from the thread
    Then the default application opens a copy named "holiday.jpg" in a temporary folder outside Kleia's folders
    And the copy holds the bytes of "holiday.jpg"

  Scenario: the name of the copy is never hidden
    Given the user registered "..notes-of-the-day.png" holding a PNG image
    When the user opens "..notes-of-the-day.png" from the thread
    Then the default application opens a copy named "notes-of-the-day.png" in a temporary folder outside Kleia's folders

  Scenario: a text attachment named run.command is opened as run.command.txt
    Given the user registered "run.command" holding plain text
    When the user opens "run.command" from the thread
    Then the default application opens a copy named "run.command.txt" in a temporary folder outside Kleia's folders

  Scenario: an attachment of another conversation is not found from this one
    Given the user registered "photo.png" holding a PNG image, for a new conversation
    And the user sends "Look" with "photo.png" in the new conversation
    When the user opens "photo.png" from the thread
    Then the action fails with the code "attachment.not_found" and the id of the attachment
    And no application is opened and no save dialog is shown

  Scenario: an attachment registered for the message being written can be opened too
    Given the user registered "photo.png" holding a PNG image
    When the user opens "photo.png" from the thread
    Then the default application opens a copy named "photo.png" in a temporary folder outside Kleia's folders

  Scenario: the copies are deleted when the app quits
    Given the user registered "holiday.jpg" holding a JPEG image
    And the user sent "Keep it" with "holiday.jpg"
    And the user opened "holiday.jpg" from the thread
    When the app quits
    Then the copy of "holiday.jpg" is gone

  Scenario: the copy of an attachment goes with its blob
    Given the user registered "holiday.jpg" holding a JPEG image
    And the user sent "Keep it" with "holiday.jpg"
    And the user opened "holiday.jpg" from the thread
    When the first conversation is deleted with its attachments
    Then the blob of "holiday.jpg" is gone
    And the copy of "holiday.jpg" is gone

  Scenario: the copies a crashed session left are deleted at the next start
    Given the system's temporary folder holds the copies an earlier session of Kleia left
    And another application keeps a file in the system's temporary folder
    When Kleia starts again
    Then the copies of the earlier session are gone
    And the system's temporary folder still holds the other files it had

  Scenario: a default application that fails is told with a code
    Given the user registered "holiday.jpg" holding a JPEG image
    And the user sent "Keep it" with "holiday.jpg"
    And the system cannot open files
    When the user opens "holiday.jpg" from the thread
    Then the action fails with the code "attachment.open_failed" and the parameters:
      | name | holiday.jpg |

  Scenario: Save as proposes the original name and writes the bytes where the user chose
    Given the user registered "holiday.jpg" holding a JPEG image
    And the user sent "Keep it" with "holiday.jpg"
    And the user will choose "Saved/copy.jpg" on their disk in the save dialog
    When the user saves "holiday.jpg" from the thread
    Then the save dialog proposed the name "holiday.jpg"
    And "Saved/copy.jpg" on the user's disk holds the bytes of "holiday.jpg"
    And "Saved/copy.jpg" on the user's disk has the mode 644

  Scenario: Save as over an existing file keeps its mode
    Given the user registered "holiday.jpg" holding a JPEG image
    And the user sent "Keep it" with "holiday.jpg"
    And the user's disk already holds "Saved/copy.jpg", readable by its owner only
    And the user will choose "Saved/copy.jpg" on their disk in the save dialog
    When the user saves "holiday.jpg" from the thread
    Then "Saved/copy.jpg" on the user's disk holds the bytes of "holiday.jpg"
    And "Saved/copy.jpg" on the user's disk has the mode 600

  Scenario: Save as proposes a name that matches the type of the file
    Given the user registered "run.command" holding plain text
    And the user will cancel the save dialog
    When the user saves "run.command" from the thread
    Then the save dialog proposed the name "run.command.txt"

  Scenario: a cancelled save dialog writes nothing
    Given the user registered "holiday.jpg" holding a JPEG image
    And the user sent "Keep it" with "holiday.jpg"
    And the user will cancel the save dialog
    When the user saves "holiday.jpg" from the thread
    Then the action succeeds
    And nothing is written on the user's disk

  Scenario: Save as refuses Kleia's own folders
    Given the user registered "holiday.jpg" holding a JPEG image
    And the user sent "Keep it" with "holiday.jpg"
    And the user will choose "holiday.jpg" in Kleia's data folder in the save dialog
    When the user saves "holiday.jpg" from the thread
    Then the action fails with the code "attachment.save_protected" and the parameters:
      | name | holiday.jpg |
    And Kleia's data folder holds no "holiday.jpg"

  Scenario Outline: an attachment that is not there is not found (<case>, <action>)
    Given the user registered "photo.png" holding a PNG image
    And the user sent "Look" with "photo.png"
    And <case>
    When the user <action> the attachment from the thread
    Then the action fails with the code "attachment.not_found" and the id of the attachment
    And no application is opened and no save dialog is shown

    Examples:
      | case                                              | action |
      | the blob of "photo.png" is removed from the store | opens  |
      | the blob of "photo.png" is removed from the store | saves  |
      | the attachment id is unknown                      | opens  |
      | the attachment id is unknown                      | saves  |
