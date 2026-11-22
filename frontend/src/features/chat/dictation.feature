# language: en
@E17-14
Feature: Dictate a message in the composer
  The user dictates instead of typing. "Dictate" (the Mic icon) first checks
  the speech model: without it, the composer offers its download, as the
  chips of E17-13 do, and records nothing; once downloaded, the user chooses
  "Dictate" again. Otherwise the webview records the microphone, and the
  composer shows the elapsed time and a Stop of its own, named "Stop
  dictation", distinct from the agent's Stop. Stopping sends the recording
  to the local transcription and types the text in at the cursor, over the
  selection, after a space only when the character before is not one;
  nothing is sent. Esc cancels the innermost thing first: the recording or
  its transcription, then, on a second Esc, the agent. The recording stops
  by itself at the duration limit (attachments.max_audio_minutes) and is
  transcribed, with a notice. A refused or missing microphone is explained,
  on macOS and Windows with where to allow it. A dictation in which nothing
  was said types nothing in. The recorder and the backend are doubles; time
  is a fake clock from 2026-11-22 09:00.

  Scenario: Dictate records, showing the elapsed time and a Stop of its own
    Given an open conversation
    When I dictate for 7 seconds
    Then the speech model was checked before the microphone was opened
    And the composer shows "0:07"
    And the composer offers "Stop dictation", showing "Stop"
    And nothing is transcribed yet

  Scenario: Stop types the transcript in at the cursor and sends nothing
    Given an open conversation
    And I typed "Hello world" with the cursor after "Hello"
    And I am dictating "meet at noon"
    When I choose "Stop dictation"
    Then the recording was stopped and transcribed once, from its bytes
    And the message field reads "Hello meet at noon world", with the cursor after "noon"
    And nothing is sent

  Scenario Outline: the dictated text goes over the selection, after a space only when needed
    Given an open conversation
    And I typed "<typed>" and selected from <from> to <to>
    And I am dictating "<said>"
    When I choose "Stop dictation"
    Then the message field reads "<reads>"

    Examples:
      | typed          | from | to | said         | reads            |
      | Call Bob today | 5    | 8  | Alice        | Call Alice today |
      | Call  today    | 5    | 5  | Bob          | Call Bob today   |
      | Dear           | 4    | 4  | Sir          | Dear Sir         |
      |                | 0    | 0  | meet at noon | meet at noon     |

  Scenario: Esc while recording cancels the dictation, not the agent
    Given an open conversation where the agent is answering "Long task"
    And I am dictating "meet at noon"
    When I press Esc
    Then the recording is cancelled and nothing is transcribed
    And the agent is still answering

  Scenario: a second Esc stops the agent
    Given an open conversation where the agent is answering "Long task"
    And I am dictating "meet at noon"
    And I pressed Esc
    When I press Esc
    Then the agent is cancelled at once

  Scenario: Esc during the transcription cancels it, and nothing is typed in
    Given an open conversation
    And I typed "Hello" with the cursor after "Hello"
    And I stopped a dictation that is still being transcribed
    When I press Esc
    Then the transcription is cancelled
    And the message field reads "Hello"

  Scenario Outline: a microphone that cannot be used is explained (<error> on <os>)
    Given an open conversation, on <os>
    And the microphone fails with "<error>"
    When I choose "Dictate"
    Then the composer alerts "<explanation>"
    And nothing is transcribed yet

    Examples:
      | error            | os      | explanation                                        |
      | NotAllowedError  | macOS   | System Settings → Privacy & Security → Microphone |
      | NotAllowedError  | Windows | Settings → Privacy & security → Microphone        |
      | NotFoundError    | macOS   | No microphone was found                            |
      | NotReadableError | Windows | The microphone is already in use                   |

  Scenario: without the speech model, Dictate offers its download and records nothing
    Given an open conversation, without the speech model "small" of 488636416 bytes
    When I choose "Dictate"
    Then the composer offers "Download the speech model (466 MB)"
    And the microphone was not opened

  Scenario: once the speech model is downloaded, the dictation waits for the user
    Given an open conversation, without the speech model "small" of 488636416 bytes
    And I chose "Dictate", then "Download the speech model (466 MB)"
    When the speech model download is done
    Then the speech model was downloaded once
    And the microphone was not opened
    And "Dictate" is enabled

  Scenario Outline: Dictate is <state> while <situation>
    Given an open conversation
    When <situation>
    Then "Dictate" is <state>

    Examples:
      | situation                               | state    |
      | a dictation is being transcribed        | disabled |
      | the speech model is being downloaded    | disabled |
      | the agent is answering "Long task"      | enabled  |

  Scenario: a dictation in which nothing was said types nothing in
    Given an open conversation
    And I typed "Hello" with the cursor after "Hello"
    And I am dictating ""
    When I choose "Stop dictation"
    Then the composer shows "No speech was heard"
    And the message field reads "Hello"

  Scenario: at the duration limit, the recording stops by itself and is transcribed
    Given an open conversation, where audio lasts at most 2 minutes
    And I am dictating "meet at noon"
    When 2 minutes pass
    Then the recording was stopped and transcribed once, from its bytes
    And the message field reads "meet at noon"
    And the composer shows "Dictation stopped at the 2-minute limit"

  Scenario Outline: a dictation that fails shows the message of its code (<code>, <locale>)
    Given an open conversation, in "<locale>"
    And I am dictating "meet at noon"
    When the transcription of the dictation fails with "<code>"
    Then the composer alerts the "<locale>" message of "<code>"

    Examples:
      | code                      | locale |
      | dictation.unreadable      | en     |
      | dictation.too_long        | fr     |
      | transcription.unavailable | en     |

  Scenario: switching to another conversation cancels the dictation
    Given an open conversation
    And I am dictating "meet at noon"
    When I open another conversation
    Then the recording is cancelled and nothing is transcribed

  Scenario: the dictation is translated
    Given an open conversation, in "fr"
    When I choose "Dicter"
    Then the composer offers "Arrêter la dictée", showing "Arrêter"
