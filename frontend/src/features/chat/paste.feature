# language: en
@E17-6
Feature: Paste attachments from the clipboard
  The composer reads the clipboard only when the user pastes into its
  field, from the paste event. A pasted image without a name of its own (a
  screenshot) is attached as a PNG named "Pasted image HH:MM", after the
  time of the paste; files copied in the file manager are attached under
  their names. A text longer than the setting (5,000 characters by default)
  is attached as the text file "Pasted text" instead of filling the field,
  and its chip offers "Paste as text" to type it in after all; a shorter
  text pastes as before. The files of a composer keep distinct names. Each
  pasted file counts the attachments already in the composer, and a refused
  one shows the message of its error code. A pasted file shows loading at
once, and one over the per-file limit is refused without being read. A
copy from a spreadsheet or a document pastes as its text.

  Scenario: a pasted screenshot is attached as "Pasted image" with the time of the paste
    Given an open conversation, at 14:05
    When I paste a PNG screenshot into the composer
    Then the composer shows "Pasted image 14:05.png"
    And "Pasted image 14:05.png" is registered with the bytes of the screenshot, with no attachment accepted yet
    And the message field is empty

  Scenario: several images in one paste get distinct names
    Given an open conversation, at 14:05
    When I paste two PNG screenshots into the composer
    Then the composer shows "Pasted image 14:05.png" and "Pasted image 14:05 (2).png"
    And "Pasted image 14:05 (2).png" is registered with "Pasted image 14:05.png" already accepted

  Scenario: files copied in the file manager are attached under their names
    Given an open conversation
    When I paste the files "report.pdf" and "photo.jpg" copied in the file manager, with their names as text
    Then the composer shows "report.pdf" and "photo.jpg"
    And the message field is empty

  Scenario: a paste counts the attachments already in the composer, and a refusal shows its error
    Given an open conversation, at 14:05
    And the composer holds "notes.md"
    When I paste a PNG screenshot into the composer, refused with "attachment.too_many" for 11 files and a limit of 10
    Then "Pasted image 14:05.png" is registered with "notes.md" already accepted
    And the chip "Pasted image 14:05.png" reads "Too many attachments: 11, the limit is 10 per message."

  Scenario: a file that cannot be read is refused on its chip
    Given an open conversation
    When I paste the file "gone.pdf" copied in the file manager, which can no longer be read
    Then the chip "gone.pdf" reads "“gone.pdf” can’t be read. Check that the file still exists and that Kleia may open it."

  Scenario: a text longer than the setting is attached as "Pasted text"
    Given an open conversation, where a pasted text is attached above 50 characters
    When I paste a text of 51 characters into the composer
    Then the composer shows "Pasted text.txt"
    And "Pasted text.txt" is registered with the text in UTF-8
    And the message field is empty

  Scenario: a shorter text pastes as before
    Given an open conversation, where a pasted text is attached above 50 characters
    When I paste a text of 50 characters into the composer
    Then the field pastes it itself
    And nothing is registered

  Scenario: the threshold is 5,000 characters by default
    Given an open conversation
    When I paste a text of 5000 characters into the composer
    Then the field pastes it itself
    When I paste a longer text of 5001 characters into the composer
    Then the composer shows "Pasted text.txt"

  Scenario: a second long text gets a distinct name
    Given an open conversation, where a pasted text is attached above 50 characters
    When I paste a text of 60 characters into the composer
    And I paste another text of 70 characters into the composer
    Then the composer shows "Pasted text.txt" and "Pasted text (2).txt"

  Scenario: a pasted text goes back into the field with "Paste as text", at the cursor
    Given an open conversation, where a pasted text is attached above 10 characters
    And I typed "Hello world" with the cursor after "Hello "
    When I paste the text "a long pasted paragraph" into the composer
    Then the composer shows "Pasted text.txt"
    And the message field reads "Hello world"
    When I choose "Paste as text: Pasted text.txt"
    Then the composer shows no attachment
    And "Pasted text.txt" is freed
    And the message field reads "Hello a long pasted paragraphworld", with the cursor after "paragraph"

  Scenario: a pasted text over the text budget still offers its choices, and "Paste as text"
    Given an open conversation, where a pasted text is attached above 10 characters
    When I paste a text of 3000 characters into the composer, over the text budget of 2048 bytes
    Then the chip "Pasted text.txt" reads "Too long to send whole (limit: 2 kB)"
    And the chip "Pasted text.txt" offers "Paste as text: Pasted text.txt"

  Scenario: an image and a short text pasted together: the image is attached and the text typed in
    Given an open conversation, at 14:05
    When I paste a PNG screenshot and the text "see this" into the composer
    Then the composer shows "Pasted image 14:05.png"
    And the message field reads "see this"

  Scenario: an image and a long text pasted together are both attached
    Given an open conversation, at 14:05, where a pasted text is attached above 10 characters
    When I paste a PNG screenshot and the text "a long pasted paragraph" into the composer
    Then the composer shows "Pasted image 14:05.png" and "Pasted text.txt"
    And the message field is empty

  Scenario: the clipboard is read only from the paste gesture
    Given an open conversation
    When I paste a PNG screenshot into the composer
    Then the composer never reads the clipboard itself

  Scenario: the names of pasted files are translated
    Given an open conversation, at 09:41, in "fr", where a pasted text is attached above 10 characters
    When I paste a PNG screenshot and the text "un long paragraphe collé" into the composer
    Then the composer shows "Image collée 09:41.png" and "Texte collé.txt"
    And the chip "Texte collé.txt" offers "Coller comme texte : Texte collé.txt"

  Scenario: a pasted file over the per-file limit is refused without being read
    Given an open conversation, where a file may hold 2048 bytes
    When I paste the file "big.pdf" of 4096 bytes copied in the file manager
    Then the chip "big.pdf" reads "“big.pdf” is too large to attach (limit: 2 kB per file)."
    And "big.pdf" was never read, nor sent to Kleia

  Scenario: pasted files show loading at once, and Enter waits for them
    Given an open conversation, at 14:05
    And I typed "Look"
    When I paste a PNG screenshot that takes time to read
    Then the chip "Pasted image 14:05.png" is loading at once
    When I press Enter
    Then nothing is sent
    When the screenshot is read
    Then the composer shows "Pasted image 14:05.png"
    And the message field reads "Look"

  Scenario: a copy from a spreadsheet pastes as its text, without its picture
    Given an open conversation
    When I paste cells copied from a spreadsheet: a picture of them, their text and their HTML
    Then the field pastes it itself
    And nothing is registered

  Scenario: a text typed in by Kleia goes through the editing command, so Undo takes it back
    Given an open conversation, at 14:05, in a WebView with the editing command
    When I paste a PNG screenshot and the text "see this" into the composer
    Then "see this" is typed in through the editing command
    And the message field reads "see this"

  Scenario: the setting is read again when the field gets the focus
    Given an open conversation, where a pasted text is attached above 50 characters
    When the setting is lowered to 10 characters
    And I focus the field and paste a text of 20 characters
    Then the composer shows "Pasted text.txt"
