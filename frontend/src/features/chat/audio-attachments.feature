# language: en
@E17-13
Feature: Audio and video on their chip and card
  An audio file or a video is attached like any file. Its chip starts its
  transcription at once, on the user's machine, and shows its progress
  ("Transcribing… 40%") with a Cancel; once done, it shows the duration of
  the file. Send waits until every audio and video is transcribed or
  removed. A transcription that stopped keeps its chip, with the message of
  its error code, and offers Retry only when retrying can help (cancelled,
  runtime unavailable, download failed); Remove is always there. Without
  the speech model, the chip offers to download it, with the size still to
  download, then its progress and a Cancel; one download serves every chip
  waiting for it, and their transcriptions start once it is done. In the
  thread, the card of an audio or a video shows its duration and offers
  "Show transcript": a read-only dialog titled with the file name and its
  duration, holding the timestamped segments.

  Scenario Outline: an attached recording or video is transcribed on its chip, and Send waits for it (<file>)
    Given an open conversation
    And I attached "<file>", <description>
    When the transcription of "<file>" reaches 40%
    Then the chip "<file>" shows "Transcribing… 40%"
    And the transcription of "<file>" was started once, for this conversation
    And "Send" is disabled

    Examples:
      | file        | description  |
      | memo.mp3    | an MP3 file  |
      | memo.m4a    | an M4A file  |
      | meeting.mp4 | an MP4 video |

  Scenario: a transcribed recording shows its duration on its chip, and can be sent
    Given an open conversation
    And I attached "memo.mp3", an MP3 file
    When the transcription of "memo.mp3" is done, lasting 185 seconds
    Then the chip "memo.mp3" shows "3:05"
    And "Send" is enabled

  Scenario: the transcription can be cancelled from its chip
    Given an open conversation
    And I attached "memo.mp3", an MP3 file, whose transcription reached 40%
    When I choose "Cancel" on the chip "memo.mp3"
    Then the transcription of "memo.mp3" is cancelled

  Scenario Outline: a transcription that stopped offers Retry only when retrying can help (<outcome>)
    Given an open conversation
    And I attached "memo.mp3", an MP3 file
    When the transcription of "memo.mp3" <outcome>
    Then the chip "memo.mp3" <offers> "Retry"
    And the chip "memo.mp3" offers "Remove memo.mp3"
    And "Send" is disabled

    Examples:
      | outcome                                          | offers         |
      | is cancelled                                     | offers         |
      | fails with "transcription.unavailable"           | offers         |
      | fails with "attachment.audio_unreadable"         | does not offer |
      | fails with "transcription.language_unsupported"  | does not offer |
      | fails with "attachment.too_long"                 | does not offer |

  Scenario Outline: a failed transcription shows the message of its code (<code>, <locale>)
    Given an open conversation, in "<locale>"
    And I attached "memo.mp3", an MP3 file
    When the transcription of "memo.mp3" fails with "<code>"
    Then the chip "memo.mp3" alerts the "<locale>" message of "<code>"

    Examples:
      | code                               | locale |
      | transcription.unavailable          | en     |
      | attachment.audio_unreadable        | fr     |
      | transcription.language_unsupported | en     |
      | attachment.too_long                | en     |
      | attachment.too_long                | fr     |

  Scenario: Retry starts the transcription again
    Given an open conversation
    And I attached "memo.mp3", an MP3 file, whose transcription was cancelled
    When I choose "Retry" on the chip "memo.mp3"
    Then the transcription of "memo.mp3" was started twice

  Scenario: without the speech model, the chip offers its download, with the size still to download
    Given an open conversation
    And I attached "memo.mp3", an MP3 file
    When the transcription of "memo.mp3" fails as the speech model "small" of 488636416 bytes is missing
    Then the chip "memo.mp3" offers "Download the speech model (466 MB)"
    And the chip "memo.mp3" offers "Remove memo.mp3"
    And "Send" is disabled

  Scenario: one download of the speech model serves every waiting chip, with its progress
    Given an open conversation
    And I attached "memo.mp3" and "meeting.mp4", both waiting for the speech model "small" of 488636416 bytes
    When I choose "Download the speech model (466 MB)" on the chip "memo.mp3"
    And the speech model download reaches 25%
    Then the speech model is downloaded once
    And the chips "memo.mp3" and "meeting.mp4" show "Downloading the speech model… 25%"
    And the chip "memo.mp3" offers "Cancel"

  Scenario: once the speech model is downloaded, the waiting transcriptions start
    Given an open conversation
    And I attached "memo.mp3" and "meeting.mp4", both waiting for the speech model "small" of 488636416 bytes
    And I chose to download the speech model on the chip "memo.mp3"
    When the speech model download is done
    Then the transcriptions of "memo.mp3" and "meeting.mp4" are started again

  Scenario: the download of the speech model can be cancelled
    Given an open conversation
    And I attached "memo.mp3" and "meeting.mp4", both waiting for the speech model "small" of 488636416 bytes
    And I chose to download the speech model on the chip "memo.mp3"
    When I choose "Cancel" on the chip "memo.mp3"
    Then the speech model download is cancelled

  Scenario: a failed download of the speech model offers Retry
    Given an open conversation
    And I attached "memo.mp3" and "meeting.mp4", both waiting for the speech model "small" of 488636416 bytes
    And I chose to download the speech model on the chip "memo.mp3"
    When the speech model download fails with "transcription.unavailable"
    Then the chip "memo.mp3" offers "Retry"

  Scenario: the card of a sent recording shows its duration and its transcript, read-only
    Given a reopened conversation whose turn "Sum it up" holds "memo.mp3" of 185 seconds
    When I choose "Show transcript" on the card "memo.mp3"
    Then the transcript of "memo.mp3" is asked for, in this conversation
    And a dialog titled "memo.mp3" and "3:05" shows the lines:
      | line                      |
      | [00:00:00] Hello everyone |
      | [00:00:02] Let us begin   |
    And the dialog offers nothing to edit or copy

  Scenario: the progress on the chip is translated
    Given an open conversation, in "fr"
    And I attached "memo.mp3", an MP3 file
    When the transcription of "memo.mp3" reaches 40%
    Then the chip "memo.mp3" shows "Transcription… 40 %"

  Scenario: the card is translated
    Given a reopened conversation whose turn "Résume" holds "memo.mp3" of 185 seconds, in "fr"
    Then the card "memo.mp3" offers "Afficher la transcription"
