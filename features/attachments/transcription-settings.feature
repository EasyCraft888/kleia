# language: en
@E38-3
Feature: Transcription provider in the settings
  The "Transcription" section of the settings chooses who transcribes the
  recordings attached to a message and the dictation: one choice for both
  (ADR 0057). It offers the OpenAI-compatible providers of the settings and
  says, for each, whether the sound leaves the computer: it does, unless
  the provider's address is on this computer (localhost, 127.0.0.0/8, ::1)
  or the provider is marked trusted. A provider marked local only costs
  nothing: it is not trusted for that. The section also says whether a
  system ffmpeg was found, and the upload limit that applies without it
  (transcription.max_upload_mib, 25 MiB by default).

  Choosing a provider the sound leaves the computer for stores the user's
  consent with the choice, dated by the clock. A change of provider writes
  one line to the application log, provider ids only, "none" naming no
  choice, and takes effect at once: the next attached recording and the
  next dictation go to the new choice, with no restart. A choice naming a
  provider the settings do not declare is refused when Kleia builds the
  transcriber from them, and so is one the sound would leave the computer
  for with no consent given for the provider's address (a choice written by
  hand, a provider moved since the consent). With no choice, transcription
  is not configured: the attachments and the dictation are refused with
  transcription.not_configured, and nothing is sent (ADR 0057, E38-16).
  Kleia no longer runs a transcriber of its own: a settings file that still
  sets the size of the removed speech model (model_size) loads, the key
  ignored, and is saved without it.

  The scenarios drive the settings service the interface calls, on a real
  configuration file, and the transcriber Kleia builds from the settings,
  which the attachments and the dictation share. The provider is replayed
  from the hand-written cassettes of the remote transcription (E38-2); the
  system ffmpeg is the fake of the remote transcription. No network: the addresses below are never reached.

  Background:
    Given the configuration file declares the providers:
      | id       | kind      | address                          | key     |
      | openai   | openai    | https://openai.replay.invalid/v1 | sk-test |
      | lmstudio | openai    | http://localhost:1234/v1         |         |
      | claude   | anthropic | https://claude.replay.invalid/v1 | sk-ant  |
    And the user has "memo.mp3", an MP3 recording of 6 seconds, 96 KiB

  Scenario: choosing OpenAI for transcription stores the consent, dated, and the next attached recording is sent to it
    Given the application log is captured
    And the clock reads "2026-11-26T09:00:00Z"
    And a system ffmpeg is installed
    And the provider answers in order:
      | answer           |
      | whisper1_memo_6s |
    When the user chooses the model "whisper-1" of "openai" for transcription
    Then the configuration file chooses the model "whisper-1" of "openai" for transcription, with the consent dated "2026-11-26T09:00:00Z"
    And the application log records 1 provider choice change of "transcription" from "none" to "openai"
    And the recording "memo.mp3" attached next is transcribed by "openai", the transcript naming it
    And the transcription provider received 1 request at "/v1/audio/transcriptions", authorised with "sk-test", for the model "whisper-1"

  Scenario: the dictation follows the transcription choice, with no restart
    Given a system ffmpeg is installed
    And the provider answers in order:
      | answer           |
      | whisper1_memo_6s |
    And the user chose the model "whisper-1" of "openai" for transcription
    When the user dictates "memo.mp3"
    Then the dictation types "Hello everyone Let us begin"
    And the transcription provider received 1 request at "/v1/audio/transcriptions", authorised with "sk-test", for the model "whisper-1"

  @E38-16
  Scenario: with no transcription provider chosen, the dictation and an attached recording are refused as not configured
    When the user dictates "memo.mp3"
    Then the dictation is refused with the code "transcription.not_configured"
    And the recording "memo.mp3" attached next is refused with the code "transcription.not_configured"
    And nothing was sent to the transcription provider

  @E38-16
  Scenario: a settings file that still sets the size of the removed speech model loads, and is saved without it
    Given the configuration file still sets the size "medium" of the removed speech model
    Then Kleia loaded the configuration file without a problem
    When the user chooses the model "whisper-1" of "lmstudio" for transcription
    Then the configuration file no longer holds "model_size"

  Scenario: a transcription provider the settings do not declare is refused when Kleia builds the transcriber
    Given the configuration file chooses the model "whisper-1" of "gone" for transcription
    When Kleia builds the transcriber from the configuration file
    Then the transcriber is refused with the code "settings.unknown_provider" and the parameters "id=gone"
    And nothing was sent to the transcription provider

  Scenario: a choice that sends the sound off the computer without the user's consent is refused when Kleia builds the transcriber
    Given the configuration file chooses the model "whisper-1" of "openai" for transcription
    When Kleia builds the transcriber from the configuration file
    Then the transcriber is refused with the code "settings.consent_required" and the parameters "id=openai"
    And nothing was sent to the transcription provider

  Scenario: the section lists the OpenAI-compatible providers and says no system ffmpeg was found, with the upload limit
    Given no ffmpeg is installed on the system
    And the configuration file sets the transcription upload limit to 50 MiB
    When the user opens the transcription section
    Then the section offers the transcription providers:
      | provider | sound leaves the computer |
      | openai   | yes                       |
      | lmstudio | no                        |
    And the section says no system ffmpeg was found, recordings over 50 MiB being refused
    And the section shows no transcription choice

  Scenario Outline: the section says whether the sound leaves the computer for <case>
    Given the configuration file also declares the OpenAI-compatible provider "<id>" at "<address>", marked <marked>
    When the user opens the transcription section
    Then the section offers "<id>" with the sound <leaves> the computer

    Examples:
      | case                                              | id     | address                          | marked  | leaves     |
      | a provider on the internet                        | cloud  | https://cloud.replay.invalid/v1  | nothing | leaving    |
      | a provider on localhost                           | box    | http://localhost:8000/v1         | nothing | staying on |
      | a provider on 127.0.0.0/8                         | loop   | http://127.0.0.2:9000/v1         | nothing | staying on |
      | a provider on ::1                                 | six    | http://[::1]:8080/v1             | nothing | staying on |
      | a provider on the local network                   | lan    | http://192.168.1.20:8000/v1      | nothing | leaving    |
      | a provider on the local network marked trusted    | lan    | http://192.168.1.20:8000/v1      | trusted | staying on |
      | a provider marked local, which only means no cost | office | https://office.replay.invalid/v1 | local   | leaving    |
