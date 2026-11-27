# language: en
@E13-18
Feature: Clipboard tools, copying a text to the clipboard
  The model can put a text on the clipboard of the computer with the tool
  clipboard.write. It only writes: Kleia never reads the clipboard. Copying
  waits for the user's approval by default, and the approval window shows the
  text that will be copied. Once approved, the clipboard holds exactly that
  text. A refused copy writes nothing. A text the clipboard does not take
  (empty, holding a NUL character, longer than the limit) is refused as an
  invalid argument before anything is asked. When the system refuses the
  clipboard, or Kleia has no clipboard on this system, the call fails with
  the code clipboard.unavailable.

  Background:
    Given the clipboard holds "Previous content"

  Scenario: the model copies a text after approval, and the clipboard holds the exact text
    When the model copies this text to the clipboard:
      """
      Meeting moved to Thursday, 10:00.
        Room: Café Lumière, 2nd floor
      """
    Then the user is asked to approve copying that text to the clipboard
    And the copy to the clipboard succeeds
    And the clipboard holds exactly that text
    And the copy to the clipboard leaves the conversation untainted

  Scenario: a copy refused by the user writes nothing
    Given the user refuses the copy to the clipboard
    When the model copies "Draft reply to Alice" to the clipboard
    Then the copy to the clipboard is rejected
    And the clipboard still holds "Previous content"

  Scenario Outline: a text the clipboard does not take is refused before the approval
    When the model copies <text> to the clipboard
    Then the copy to the clipboard ends with invalid arguments
    And the user is not asked to approve a copy to the clipboard
    And the clipboard still holds "Previous content"

    Examples:
      | text                                   |
      | an empty text                          |
      | a text holding a NUL character         |
      | a text longer than the clipboard limit |

  Scenario: the system refusing the clipboard ends the copy with clipboard.unavailable
    Given the system refuses to write the clipboard
    When the model copies "Draft reply to Alice" to the clipboard
    Then the copy to the clipboard fails with the code "clipboard.unavailable"
    And the clipboard still holds "Previous content"

  Scenario: without a clipboard on this system, the copy fails with clipboard.unavailable
    Given Kleia has no clipboard on this system
    When the model copies "Draft reply to Alice" to the clipboard
    Then the copy to the clipboard fails with the code "clipboard.unavailable"
