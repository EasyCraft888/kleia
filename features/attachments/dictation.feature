# language: en
@E17-14
Feature: Dictation
  The composer records the microphone, then hands the bytes of the
  recording to the interface's DictationService, which transcribes them by
  the provider chosen for transcription (ADR 0039, ADR 0057) and answers
  the plain text: the
  segments, trimmed, empty ones skipped, joined by one space. A dictation is
  not an attachment: nothing of it is stored, neither a blob nor a message,
  and nothing is sent. It is bounded by the duration limit of audio
  (attachments.max_audio_minutes) and by the per-file size limit; a longer
  or larger recording is refused with the limit, in minutes. Cancelling the
  call cancels the transcription. The failures of the transcription keep
  their codes (transcription.*), those of the recording itself have their
  own (dictation.*). With no provider chosen, the dictation fails with
  transcription.not_configured, and the interface learns it before the
  microphone is opened (E38-16).

  The scenarios drive the interface's DictationService on the transcriber
  of the session manager, the transcribertest double in place of the chosen
  provider (with no provider chosen, the transcriber Kleia builds from the
  settings), with the real attachment store and database to show that
  nothing is kept.

  Background:
    Given Kleia runs in a fresh application folder with a model that reads images
    And a transcription provider is chosen

  Scenario: a dictation answers the spoken text, and keeps nothing of the recording
    Given the transcriber answers the segments:
      | start | end | text               |
      | 0.0   | 2.5 | " Hello everyone " |
      | 2.5   | 3.0 | "   "              |
      | 3.0   | 6.0 | "Let us begin"     |
    And the user recorded a WebM recording
    When the user dictates the recording
    Then the dictation answers "Hello everyone Let us begin"
    And the transcriber was given the recording, within 60 minutes
    And nothing of the dictation is stored

  Scenario Outline: a dictation that cannot be made fails with the code <code>
    Given the user recorded a WebM recording
    And <situation>
    When the user dictates the recording
    Then the dictation fails with the code "<code>" and the parameters "<parameters>"
    And the transcriber was asked <asked> times
    And nothing of the dictation is stored

    Examples:
      | situation                                                                             | code                               | parameters  | asked |
      | the recording is empty                                                                | dictation.unreadable               |             | 0     |
      | the transcriber cannot read the audio of the file                                     | dictation.unreadable               |             | 1     |
      | the recording lasts longer than the 15 minutes the settings allow                     | dictation.too_long                 | limit=15    | 1     |
      | the recording is larger than the 1 MB the settings allow per file                     | dictation.too_long                 | limit=60    | 0     |
      | the transcriber is unavailable                                                        | transcription.unavailable          |             | 1     |
      | the transcription language is "xx", which the transcription provider does not support | transcription.language_unsupported | language=xx | 1     |

    @E38-2
    Examples: a remote transcription provider keeps the settings code of the provider
      | situation                                               | code                           | parameters | asked |
      | the transcription provider "openai" refuses its API key | settings.provider_unauthorized | id=openai  | 1     |

    @E38-16
    Examples: with no provider chosen, the dictation is not configured, and the double is not asked
      | situation                           | code                         | parameters | asked |
      | no transcription provider is chosen | transcription.not_configured |            | 0     |

  Scenario: a dictation is cancelled with its call, and nothing is kept of it
    Given the user recorded a WebM recording
    And the transcriber takes a long time
    When the user dictates the recording and the interface cancels the call once it runs
    Then the dictation fails with the code "cancelled" and the parameters ""
    And nothing of the dictation is stored

  @E38-16
  Scenario: with a provider chosen, the interface is told the dictation can be transcribed
    When the interface asks whether a dictation can be transcribed
    Then it is told the dictation can be transcribed

  @E38-16
  Scenario: with no provider chosen, the interface learns the transcription is not configured before anything is recorded
    Given no transcription provider is chosen
    When the interface asks whether a dictation can be transcribed
    Then it is told the code "transcription.not_configured"
