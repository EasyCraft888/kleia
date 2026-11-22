# language: en
@E17-12
Feature: Local transcription runtime
  Kleia turns an audio file, or the audio track of a video, into text with
  timestamps, on the user's machine. A downloaded ffmpeg decoder converts
  the file to 16 kHz mono WAV, then one whisper.cpp process runs for that
  file alone and exits. The transcript carries the segments (start, end,
  text), the language, the duration and the decoder that was used.

  The whisper.cpp and ffmpeg runtimes are pinned per target (URL and
  SHA-256), downloaded at first use, verified before every start and never
  embedded. The speech model is never downloaded silently: transcribing
  without it fails with a typed outcome giving its size and its source, and
  only an explicit download, with progress and cancel, fetches it. Nothing
  else leaves the machine.

  The scenarios drive the transcriber port with a fake whisper-cli and a
  fake ffmpeg, never the real binaries and never the network. Real binaries
  and downloads are tagged @network.

  Background:
    Given the transcription runtime is pinned and installed with fake executables
    And the speech model "small" is installed

  Scenario Outline: a <format> file is decoded and transcribed with timestamps
    Given the user has a <format> file "<file>"
    When the user transcribes "<file>"
    Then the decoder received "<file>" and produced a 16 kHz mono WAV
    And the transcript has the segments:
      | start | end | text           |
      | 0.0   | 2.5 | Hello everyone |
      | 2.5   | 6.0 | Let us begin   |
    And the transcript says the language is "en"
    And the transcript records the decoder that was used
    And the process ended and nothing else left the machine

    Examples:
      | format | file          |
      | MP3    | memo.mp3      |
      | M4A    | memo.m4a      |
      | WAV    | memo.wav      |
      | OGG    | memo.ogg      |
      | FLAC   | memo.flac     |
      | WebM   | memo.webm     |
      | MP4    | meeting.mp4   |
      | MOV    | meeting.mov   |

  Scenario: the configured language and model size reach the runtime, and the defaults are automatic and small
    Given the configuration file has no transcription settings
    Then the transcription settings are language automatic and model size "small"
    When the user sets the transcription language "fr" and the model size "medium" and transcribes "memo.mp3"
    Then the configuration file keeps the language "fr" and the model size "medium"
    And whisper was run with the language "fr" and the model "medium"

  Scenario: without the speech model, transcribing asks for the download and fetches nothing
    Given the speech model "small" is not installed
    When the user transcribes "memo.mp3"
    Then the transcription is refused as model missing, with its size and its source
    And nothing was downloaded
    And no whisper process was started

  Scenario: the explicit download reports its progress, checks the model, then transcribing works
    Given the speech model "small" is not installed
    When the user accepts the download of the speech model "small"
    Then the download reported a progress rising up to 100 percent
    And the downloaded model matches its pinned SHA-256
    And transcribing "memo.mp3" returns a transcript

  Scenario Outline: a transcription that cannot run is refused with <outcome>
    Given <situation>
    When the user transcribes "<file>"
    Then the transcription is refused as <outcome>
    And no whisper process is left running

    Examples:
      | situation                                             | file       | outcome              |
      | the runtime pins are empty                            | memo.mp3   | unavailable          |
      | the whisper runtime does not match its pinned SHA-256 | memo.mp3   | unavailable          |
      | the file "broken.mp3" is not audio                    | broken.mp3 | audio unreadable     |
      | the language "xx" is not supported by the model       | memo.mp3   | language unsupported |

  Scenario: cancelling kills the running process and leaves no orphan
    Given whisper takes a long time on "long.mp3"
    When the user transcribes "long.mp3" and cancels while it runs
    Then the transcription ends as cancelled
    And no whisper process is left running
    And no decoder process is left running

  @E17-14
  Scenario: what whisper writes for what is not speech is left out of the transcript
    Given whisper also writes "[BLANK_AUDIO]" for the silence after the speech
    When the user transcribes "memo.webm"
    Then the transcript has the segments:
      | start | end | text           |
      | 0.0   | 2.5 | Hello everyone |
      | 2.5   | 6.0 | Let us begin   |

  @E17-14
  Scenario Outline: the audio given to the transcription leaves no file behind once it <ends>
    Given the system's temporary folder is watched
    And <situation>
    When <transcription>
    Then the system's temporary folder holds nothing of the transcription

    Examples:
      | ends         | situation                               | transcription                                             |
      | succeeds     | the user has a WebM file "memo.webm"    | the user transcribes "memo.webm"                          |
      | fails        | the file "broken.mp3" is not audio      | the user transcribes "broken.mp3"                         |
      | is cancelled | whisper takes a long time on "long.mp3" | the user transcribes "long.mp3" and cancels while it runs |
