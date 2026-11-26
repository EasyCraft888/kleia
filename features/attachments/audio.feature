# language: en
@E17-13
Feature: Audio and video attachments
  An audio file, or a video, is attached like any file (picker, drop,
  paste). As soon as it is attached the composer starts its transcription,
  on the user's machine (ADR 0037), with its progress, and the user may
  cancel it. The model reads the transcript as text, between delimiters
  naming the file and marked as a transcript, one "[hh:mm:ss] text" line
  per segment, never the audio; of a video only the sound is transcribed.
  The transcript is stored with the attachment as a derived blob (ADR
  0038): reopening the conversation, or attaching the same bytes again,
  never transcribes again, and the interface can show it. Sending waits
  until every audio and video is transcribed or removed. A file longer
  than the duration limit (the setting attachments.max_audio_minutes, 60
  minutes by default) is refused, with the limit. A transcript is a
  document text: over the text budget the user chooses, as for any text.
  The speech model is never downloaded silently: without it the
  transcription fails with its size and its source, and only the user's
  explicit download fetches it, with its progress.

  The scenarios drive the interface's ChatService and SpeechModelService on
  the real session manager, agent loop, attachment Keeper and database,
  with the transcribertest double in place of the transcription runtime.

  Background:
    Given Kleia runs in a fresh application folder with a model that reads images
    And the model does not read images
    And the speech model is installed

  Scenario: an audio file is not sent until it is transcribed
    Given the user registered "memo.mp3" holding an MP3 recording
    When the user sends "Sum it up" with "memo.mp3"
    Then the send fails with the code "attachment.transcript_missing" and the parameters:
      | name | memo.mp3 |
    And nothing reaches the model
    And the saved conversation holds no message

  Scenario Outline: a transcribed <file kind> reaches the model as its transcript text, never as <kind>
    Given the user registered "<file>" holding <content>
    And "<file>" was transcribed
    When the user sends "Sum it up" with "<file>"
    Then the model reads "Sum it up", then the block:
      """
      <file name="<file>" transcript="true">
      [00:00:00] Hello everyone
      [00:00:02] Let us begin
      </file>
      """
    And the transcriber was given the bytes of "<file>", within 60 minutes

    Examples:
      | file kind | file        | content          | kind  |
      | recording | memo.mp3    | an MP3 recording | audio |
      | recording | memo.m4a    | an M4A recording | audio |
      | video     | meeting.mp4 | an MP4 video     | video |

  Scenario: the transcription reports its progress, then the duration of the file
    Given the user registered "memo.mp3" holding an MP3 recording
    When the composer starts the transcription of "memo.mp3"
    Then the interface is told the transcription of "memo.mp3" ran at 0%, 100%, then is done, lasting 6 seconds

  Scenario: the transcript is stored with its attachment, and reopening shows it without transcribing again
    Given the user registered "memo.mp3" holding an MP3 recording
    And "memo.mp3" was transcribed and the user sent "Sum it up" with it
    And the transcript of "memo.mp3" and the blob of "memo.mp3" were stored 2 hours ago
    And Kleia starts again
    When the interface opens the conversation
    Then the attachment "memo.mp3" of the conversation lasts 6 seconds
    And the interface shows the transcript of "memo.mp3" of the conversation, lasting 6 seconds, with the segments:
      | start | end | text           |
      | 0.0   | 2.5 | Hello everyone |
      | 2.5   | 6.0 | Let us begin   |
    And the transcript of "memo.mp3" is still stored
    And the transcriber was asked 1 time

  Scenario: an earlier message reads its stored transcript again, without transcribing
    Given the user registered "memo.mp3" holding an MP3 recording
    And "memo.mp3" was transcribed and the user sent "Sum it up" with it
    And Kleia starts again
    When the user sends "And the end?" with no attachment
    Then the model reads in the earlier message "Sum it up", then the transcript of "memo.mp3"
    And the transcriber was asked 1 time

  Scenario: the same recording attached again reuses its stored transcript
    Given the user registered "memo.mp3" holding an MP3 recording
    And "memo.mp3" was transcribed and the user sent "Sum it up" with it
    And Kleia starts again
    When the user registers "memo.mp3" again and the composer starts its transcription
    Then the interface is told the transcription of "memo.mp3" is done, lasting 6 seconds
    And the transcriber was asked 1 time

  Scenario: a file longer than the duration limit is refused, with the limit
    Given the attachment settings allow 15 minutes of audio
    And the transcriber finds the audio longer than the limit it is given
    And the user registered "lecture.mp3" holding an MP3 recording
    When the composer starts the transcription of "lecture.mp3"
    Then the interface is told the transcription of "lecture.mp3" failed with the code "attachment.too_long" and the parameters:
      | name  | lecture.mp3 |
      | limit | 15          |
    And the transcriber was given the bytes of "lecture.mp3", within 15 minutes

  Scenario Outline: a transcription that cannot run is reported with the code <code>
    Given <situation>
    And the user registered "memo.mp3" holding an MP3 recording
    When the composer starts the transcription of "memo.mp3"
    Then the interface is told the transcription of "memo.mp3" failed with the code "<code>" and the parameters "<parameters>"

    Examples:
      | situation                                                                                                                    | code                               | parameters                                                                                                   |
      | the transcription runtime is unavailable                                                                                     | transcription.unavailable          |                                                                                                              |
      | the transcriber cannot read the audio of the file                                                                            | attachment.audio_unreadable        | name=memo.mp3                                                                                                |
      | the transcription language is "xx", which the speech model does not support                                                  | transcription.language_unsupported | language=xx                                                                                                  |
      | the speech model is missing: "small", of 488636416 bytes, from "https://huggingface.co/ggerganov/whisper.cpp/ggml-small.bin" | transcription.model_missing        | modelSize=small; size=488636416; source=https://huggingface.co/ggerganov/whisper.cpp/ggml-small.bin         |

    @E38-2
    Examples: a remote transcription provider keeps the settings code of the provider
      | situation                                               | code                           | parameters |
      | the transcription provider "openai" refuses its API key | settings.provider_unauthorized | id=openai  |

  Scenario: a transcription can be cancelled, and nothing is kept of it
    Given the transcriber takes a long time
    And the user registered "memo.mp3" holding an MP3 recording
    When the composer starts the transcription of "memo.mp3" and the user cancels it once it runs
    Then the interface is told the transcription of "memo.mp3" was cancelled
    And only the blob of "memo.mp3" is stored

  Scenario: removing a file while it is transcribed cancels the transcription
    Given the transcriber takes a long time
    And the user registered "memo.mp3" holding an MP3 recording
    When the composer starts the transcription of "memo.mp3" and the user removes it from the composer once it runs
    Then the interface is told the transcription of "memo.mp3" was cancelled
    And the blob of "memo.mp3" is gone

  Scenario: the speech model is offered with its size and its source, and nothing is downloaded by itself
    Given the speech model is missing: "small", of 488636416 bytes, from "https://huggingface.co/ggerganov/whisper.cpp/ggml-small.bin"
    When the interface asks what the speech model needs
    Then it is offered the speech model "small", of 488636416 bytes, from "https://huggingface.co/ggerganov/whisper.cpp/ggml-small.bin"
    And the speech model was downloaded 0 times

  Scenario: the user's download of the speech model reports its progress, then the model is in place
    Given the speech model is missing: "small", of 488636416 bytes, from "https://huggingface.co/ggerganov/whisper.cpp/ggml-small.bin"
    When the user downloads the speech model
    Then the interface is told the speech model download ran at 0%, 100%, then is done
    And the speech model was downloaded 1 time
    And the interface is told the speech model needs nothing more

  Scenario: a transcript over the text budget waits for the user's choice, like any text
    Given the attachment settings allow 1 KB of text
    And the transcriber answers 100 segments of speech
    And the user registered "memo.mp3" holding an MP3 recording
    And "memo.mp3" was transcribed
    When the user sends "Sum it up" with "memo.mp3"
    Then the send fails with the code "attachment.over_budget"
    And nothing reaches the model
