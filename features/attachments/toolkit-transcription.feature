# language: en
@E38-13
Feature: Transcription through the Kleia toolkit
  The transcription can be chosen to run on the Kleia toolkit (ADR 0065):
  transcription.provider names "kleia_toolkit", the endpoint of the
  toolkit section of the settings (toolkit.url, http://127.0.0.1:8765 by
  default), not a provider of the settings. Kleia prepares the recordings
  as the remote transcription does (E38-2), then sends them to the
  toolkit's gateway through an upload and a transcription job (ADR 0084,
  E45-4), naming no model: the gateway sends them to its speaches on the
  model it serves (KLEIA_TOOLKIT_TRANSCRIPTION_MODEL, by default
  "deepdml/faster-whisper-large-v3-turbo-ct2"). The
  attachments and the dictation share the choice (E38-3).

  On this computer (localhost, 127.0.0.0/8, ::1) the toolkit gets no
  credential and needs no consent. On another host the sound leaves the
  computer: the transcription consent is needed, given for the toolkit's
  address (E45-7; one given for "<toolkit URL>/v1" before is asked
  again), unless the toolkit is marked trusted. The toolkit
  transcribes long files whole: a recording over the upload limit
  (transcription.max_upload_mib, 25 MiB by default) is sent in one piece,
  never split, and a video's sound alone as FLAC. An unreachable toolkit
  is settings.provider_unreachable {id: kleia_toolkit}, logged once in
  the application log; the recording is never sent to another provider.

  The scenarios drive the transcriber Kleia builds from a real
  configuration file, which the attachments and the dictation share. The
  toolkit is the real gateway on an in-memory gRPC listener at the
  toolkit's address; its speaches is replayed from the hand-written
  cassettes of the remote transcription (E38-2), behind the same in-order
  queue; a declared provider "openai" stands for anywhere else the sound
  could go. The system ffmpeg is the fake of the remote transcription. No
  network.

  Background:
    Given the configuration file declares the providers:
      | id     | kind   | address                          | key     |
      | openai | openai | https://openai.replay.invalid/v1 | sk-test |
    And the user has "memo.mp3", an MP3 recording of 6 seconds, 96 KiB

  Scenario: a recording attached to a message is transcribed by the toolkit on this computer, with no credential and no consent
    Given a system ffmpeg is installed
    And the Kleia toolkit answers in order:
      | answer           |
      | whisper1_memo_6s |
    And the configuration file chooses the Kleia toolkit for transcription
    Then the recording "memo.mp3" attached next is transcribed by "kleia_toolkit", the transcript naming it
    And the toolkit's gateway at "127.0.0.1:8765" transcribed it, its speaches receiving 1 request for the model "deepdml/faster-whisper-large-v3-turbo-ct2", with no credential

  Scenario: the dictation is transcribed by the toolkit at the address of the settings
    Given the Kleia toolkit answers in order:
      | answer           |
      | whisper1_memo_6s |
    And the configuration file sets the toolkit at "http://localhost:9000"
    And the configuration file chooses the Kleia toolkit for transcription
    When the user dictates "memo.mp3"
    Then the dictation types "Hello everyone Let us begin"
    And the toolkit's gateway at "localhost:9000" transcribed it, its speaches receiving 1 request for the model "deepdml/faster-whisper-large-v3-turbo-ct2", with no credential

  Scenario: without a system ffmpeg, a recording over the upload limit is sent whole to the toolkit
    Given no ffmpeg is installed on the system
    And the user has "lecture.mp3", an MP3 recording of 40 minutes, 37 MiB
    And the Kleia toolkit answers in order:
      | answer                   |
      | whisper1_interview_20min |
    And the configuration file chooses the Kleia toolkit for transcription
    Then the recording "lecture.mp3" attached next is transcribed by "kleia_toolkit", the transcript naming it
    And the toolkit's gateway at "127.0.0.1:8765" transcribed it, its speaches receiving 1 request for the model "deepdml/faster-whisper-large-v3-turbo-ct2", with no credential
    And the upload was the bytes of "lecture.mp3" as they are, named as a "mp3" file

  Scenario: with a system ffmpeg, a 25-minute WAV over the upload limit is sent whole to the toolkit, not split
    Given a system ffmpeg is installed
    And the user has "board.wav", a WAV recording of 25 minutes, 46 MiB
    And the Kleia toolkit answers in order:
      | answer                |
      | whisper1_board_chunk1 |
    And the configuration file chooses the Kleia toolkit for transcription
    Then the recording "board.wav" attached next is transcribed by "kleia_toolkit", the transcript naming it
    And the toolkit's gateway at "127.0.0.1:8765" transcribed it, its speaches receiving 1 request for the model "deepdml/faster-whisper-large-v3-turbo-ct2", with no credential
    And the upload was the bytes of "board.wav" as they are, named as a "wav" file

  Scenario: with a system ffmpeg, a long video is sent to the toolkit as its decoded sound alone, in one FLAC piece
    Given a system ffmpeg is installed
    And the user has "meeting.mov", a MOV video of 25 minutes, 46 MiB
    And the Kleia toolkit answers in order:
      | answer                |
      | whisper1_board_chunk1 |
    And the configuration file chooses the Kleia toolkit for transcription
    Then the recording "meeting.mov" attached next is transcribed by "kleia_toolkit", the transcript naming it
    And the toolkit's gateway at "127.0.0.1:8765" transcribed it, its speaches receiving 1 request for the model "deepdml/faster-whisper-large-v3-turbo-ct2", with no credential
    And the uploads were FLAC files of 16 kHz mono, lasting in order:
      | seconds |
      | 1500    |
    And no upload holds the bytes of "meeting.mov"

  Scenario Outline: a toolkit on another host is refused without the consent for its address (<case>)
    Given the configuration file sets the toolkit at "http://192.168.1.20:8765"
    And the configuration file chooses the Kleia toolkit for transcription
    And <consent>
    When Kleia builds the transcriber from the configuration file
    Then the transcriber is refused with the code "settings.consent_required" and the parameters "id=kleia_toolkit"
    And nothing was sent to the transcription provider

    Examples:
      | case                         | consent                                                                                 |
      | no consent                   | the user gave no consent to send recordings                                             |
      | a consent for another address | the configuration file holds the consent to send recordings to "http://192.168.1.30:8765" |
      | a consent for its former /v1 address | the configuration file holds the consent to send recordings to "http://192.168.1.20:8765/v1" |

  Scenario Outline: a toolkit on another host transcribes when <case>
    Given the Kleia toolkit answers in order:
      | answer           |
      | whisper1_memo_6s |
    And the configuration file sets the toolkit at "http://192.168.1.20:8765"<trusted>
    And the configuration file chooses the Kleia toolkit for transcription
    And <consent>
    Then the recording "memo.mp3" attached next is transcribed by "kleia_toolkit", the transcript naming it
    And the toolkit's gateway at "192.168.1.20:8765" transcribed it, its speaches receiving 1 request for the model "deepdml/faster-whisper-large-v3-turbo-ct2", with no credential

    Examples:
      | case                                    | trusted          | consent                                                                                 |
      | it is marked trusted                    | , marked trusted | the user gave no consent to send recordings                                             |
      | the consent was given for its address   |                  | the configuration file holds the consent to send recordings to "http://192.168.1.20:8765" |

  Scenario: an unreachable toolkit gives its code, logged once, and the recording goes nowhere else
    Given the application log is captured
    And the Kleia toolkit does not answer at its address
    And the configuration file chooses the Kleia toolkit for transcription
    When Kleia transcribes the recording "memo.mp3" attached next
    Then the transcription is refused with the code "settings.provider_unreachable" and the parameters "id=kleia_toolkit"
    And the failure is still a failure of the transcription
    And the application log records 1 failure of the transcription provider "kleia_toolkit" with the code "settings.provider_unreachable"
    And nothing was sent to the transcription provider
