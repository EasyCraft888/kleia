# language: en
@E8-7
Feature: Notes view
  The notes are listed in the side panel opened from the sidebar, with a
  search; a note opens in an editor: its title and its Markdown text, with a
  preview. Saving writes the note at once, without the assistant; deleting
  it asks first, then removes it for good. Unsaved
  changes are never lost silently: leaving the note asks first, and a note
  that changed meanwhile is not overwritten. Every view follows the changes
  of the assistant. The results of the notes tools in the thread open the
  note in the panel. Today is November 22, 2026.

  Background:
    Given my notes are:
      | id | title           | updated              | body                           |
      | n1 | Garden          | 2026-11-20T10:00:00Z | Plant the **tulips** in March. |
      | n2 | Call the notary | 2026-11-21T10:00:00Z | Ask about the deed.            |

  Scenario: the notes panel opens from the sidebar with the notes, the most recent first
    When I open "Notes" in the sidebar
    Then the notes listed are "Call the notary, Garden"
    And "Garden" shows the date "Nov 20, 2026"

  Scenario: the search filters the notes
    Given the side panel "Notes" is open
    When I search the notes for "tulips"
    Then the notes listed are "Garden"

  Scenario: editing and saving a note
    Given the note "Garden" is open in the editor
    When I change its text to "Plant the roses." and click "Save"
    Then the note "n1" is saved, based on "2026-11-20T10:00:00Z", with the text "Plant the roses."
    And the editor does not show "Unsaved changes"

  Scenario: the keyboard shortcut saves the note
    Given the note "Garden" is open in the editor
    And I changed its text to "Plant the roses."
    When I press Ctrl+S
    Then the note "n1" is saved, based on "2026-11-20T10:00:00Z", with the text "Plant the roses."

  Scenario: the preview renders the Markdown
    Given the note "Garden" is open in the editor
    When I switch to "Preview"
    Then the preview shows "tulips" in bold

  Scenario: the split view shows the text beside its live preview
    Given the note "Garden" is open in the editor
    When I switch to "Split"
    And I changed its text to "Plant the **roses** first."
    Then the live preview shows "roses" in bold
    And the editor still shows the text "Plant the **roses** first."

  Scenario: creating a note
    Given the side panel "Notes" is open
    When I create the note "Groceries" with the text "- bread"
    Then the note "Groceries" is created with the text "- bread"
    And the editor does not show "Unsaved changes"

  Scenario: leaving a note with unsaved changes asks first
    Given the note "Garden" is open in the editor
    And I changed its text to "Plant the roses."
    When I go back to all the notes
    Then I am asked "Discard your changes?"
    And the editor still shows the text "Plant the roses."

  Scenario: discarding the unsaved changes
    Given the note "Garden" is open in the editor
    And I changed its text to "Plant the roses."
    And I went back to all the notes
    When I choose "Discard"
    Then the notes listed are "Call the notary, Garden"
    And the note "n1" was not saved

  Scenario: closing the panel with unsaved changes asks first
    Given the note "Garden" is open in the editor
    And I changed its text to "Plant the roses."
    When I close the side panel
    Then I am asked "Discard your changes?"

  Scenario: a note changed meanwhile is not overwritten
    Given the note "Garden" is open in the editor
    And I changed its text to "Plant the roses."
    And the assistant changed the text of the note "n1" to "Plant the tulips and the crocuses."
    When I click "Save"
    Then the editor says "This note changed since you opened it: your text is not saved."
    And the editor still shows the text "Plant the roses."

  Scenario: reloading after a conflict shows the current note
    Given the note "Garden" is open in the editor
    And I changed its text to "Plant the roses."
    And the assistant changed the text of the note "n1" to "Plant the tulips and the crocuses."
    And I clicked "Save"
    When I click "Reload" and confirm "Discard"
    Then the editor shows the text "Plant the tulips and the crocuses."

  Scenario: a change of the assistant refreshes the list
    Given the side panel "Notes" is open
    When the assistant creates the note "Ideas"
    Then the notes listed are "Ideas, Call the notary, Garden"

  Scenario: a change of the assistant reloads a note open without changes
    Given the note "Garden" is open in the editor
    When the assistant changes the text of the note "n1" to "Plant the tulips and the crocuses."
    Then the editor shows the text "Plant the tulips and the crocuses."
    And the editor does not show "Unsaved changes"

  Scenario: a note read by the assistant opens in the panel from the thread
    Given a conversation where the assistant read the note "n1"
    And the conversation is open
    When I click "Open" on the note "Garden" in the thread
    Then the side panel "Notes" shows the note "Garden" in the editor

  Scenario: a search of the assistant lists the hits in the thread
    Given a conversation where the assistant searched the notes for "deed"
    When I open the conversation
    Then the thread lists the note "Call the notary" with "Ask about the deed."

  Scenario: a result without usable data keeps the text of the tool block
    Given a conversation where the list of the assistant returned unreadable data and the text "n1 Garden"
    When I open the conversation
    And I expand the block "notes.list"
    Then the result "n1 Garden" is shown as text

  Scenario: a refused action shows its translated message
    Given the side panel "Notes" is open
    And the note "n2" no longer exists
    When I open the note "Call the notary"
    Then the side panel "Notes" shows the error "This note no longer exists."

  Scenario: deleting a note after confirming
    Given the note "Garden" is open in the editor
    And I changed its text to "Plant the roses."
    When I click "Delete" and choose "Delete" in "Delete “Garden”?"
    Then the notes listed are "Call the notary"
    And the note "n1" was deleted

  Scenario: cancelling the deletion keeps the note
    Given the note "Garden" is open in the editor
    When I click "Delete" and choose "Cancel" in "Delete “Garden”?"
    Then the note "n1" was not deleted
    And the editor still shows the text "Plant the **tulips** in March."

  @E36-3
  Scenario: the scratchpad of the assistant stays folded and is saved as a note
    Given a conversation where the assistant wrote the scratchpad "3/10 emails done" on "2026-11-22T09:00:00Z"
    When I open the conversation
    Then the block "scratchpad.write" is folded and says "Scratchpad · 16 bytes"
    When I click "Save as note" under the scratchpad
    Then the note "Scratchpad of Nov 22, 2026" is created with the text "3/10 emails done"
    And the side panel "Notes" shows the note "Scratchpad of Nov 22, 2026" in the editor

  @E36-3
  Scenario: an empty scratchpad offers nothing to save
    Given a conversation where the assistant read an empty scratchpad
    When I open the conversation
    Then the thread offers no "Save as note"
