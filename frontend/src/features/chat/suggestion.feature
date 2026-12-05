# language: en
@F15-4
Feature: Next-message suggestion with Tab
  Once a turn ended properly, the light model may suggest the next message.
  It shows as grey text in the empty composer with a "Tab" hint, and a
  screen reader hears it once. Tab types it in, as a paste does, so Undo
  takes it back; it is never sent on its own: Enter sends it like any
  message. The first character typed hides it for this turn. A suggestion
  that comes more than 3 seconds after the end of the turn is ignored.

  Scenario: a suggestion shows in the empty composer after the turn
    Given an open conversation whose turn just ended
    When the suggestion "What about the train to Porto?" arrives
    Then the composer shows "What about the train to Porto?" in grey with the hint "Tab", hidden from screen readers
    And the screen reader hears "Suggestion: What about the train to Porto? — press Tab to use it."

  Scenario: Tab types the suggestion in without sending it, and Enter sends it
    Given an open conversation whose turn just ended, in a WebView with the editing command
    And the suggestion "What about the train to Porto?" arrived
    When the user presses Tab in the composer
    Then "What about the train to Porto?" is typed in through the editing command
    And the message field reads "What about the train to Porto?"
    And nothing was sent
    When the user presses Enter
    Then the message "What about the train to Porto?" is sent

  Scenario: the first character typed hides the suggestion for good
    Given an open conversation whose turn just ended
    And the suggestion "What about the train to Porto?" arrived
    When the user types "Y" then erases it
    Then the composer shows no suggestion

  Scenario: Tab without a suggestion keeps its usual behaviour
    Given an open conversation whose turn just ended
    When the user presses Tab in the composer
    Then the key was left to the page

  Scenario: while the skill menu is open, Tab picks the skill
    Given an open conversation with the enabled skill "weekly-review", whose turn just ended
    And the suggestion "What about the train to Porto?" arrived
    When the user types "/week" and presses Tab
    Then the composer shows the chip "Skill weekly-review"
    And the message field reads ""

  Scenario: a suggestion that comes too late is ignored
    Given an open conversation whose turn just ended
    When the suggestion "What about the train to Porto?" arrives 4 seconds later
    Then the composer shows no suggestion

  Scenario: the suggestion stays with its conversation
    Given an open conversation whose turn just ended
    And the suggestion "What about the train to Porto?" arrived
    When the user opens another conversation
    Then the composer shows no suggestion

  Scenario: the screen reader hears the suggestion in French
    Given an open conversation in French whose turn just ended
    When the suggestion "Et le train pour Porto ?" arrives
    Then the screen reader hears "Suggestion : Et le train pour Porto ? — appuyez sur Tab pour la reprendre."
