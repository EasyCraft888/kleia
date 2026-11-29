# language: en
@E45-4
Feature: Recordings transcribed through the toolkit gateway's uploads and jobs
  With the Kleia toolkit chosen for transcription, Kleia prepares a
  recording on this computer as for any provider (E38-2): a format speaches
  takes that carries no picture goes as it is; anything else, and a video
  when a system ffmpeg is there, is decoded to its sound alone, 16 kHz
  mono, as FLAC (the bytes start with "fLaC"), in one piece. It then
  uploads it to the toolkit's gateway with the purpose AUDIO (ADR 0084),
  submits a transcription job (Transcription.Submit), watches it and
  acknowledges it, as the documents do (E45-3). The gateway sends the file
  whole to speaches and enforces the duration limit on its answer, the
  text dropped: a recording too long is the same failure as on this
  computer, even when no ffmpeg measured it here. A recording over the
  gateway's audio limit (KLEIA_TOOLKIT_AUDIO_MAX_BYTES) is
  transcription.file_too_large, nothing sent to speaches. Kleia names no
  model: only the gateway knows the one it serves, and a model saved with
  the toolkit's choice is ignored. Kleia waits
  twice the duration limit at most: past it, settings.provider_timeout
  {id: kleia_toolkit, capability: transcription}, the job cancelled. An
  OpenAI-compatible provider is unchanged: WAV chunks.

  The gateway is the real one on an in-memory gRPC listener at the
  toolkit's address, its jobs in an in-memory Redis and its uploads in a
  temporary folder; its speaches replays, one answer per request and in
  order, the hand-written cassettes of the remote transcription, and keeps
  what each request carried. The system ffmpeg is the fake of the remote
  transcription, writing silence as long as the recording. No network.

  Background:
    Given the configuration file declares the providers:
      | id     | kind   | address                          | key     |
      | openai | openai | https://openai.replay.invalid/v1 | sk-test |
    And the user has "memo.mp3", an MP3 recording of 6 seconds, 96 KiB

  Scenario: a video recording is transcribed through the toolkit gateway as FLAC
    Given a system ffmpeg is installed
    And the user has "meeting.mov", a MOV video of 25 minutes, 46 MiB
    And the Kleia toolkit answers in order:
      | answer                |
      | whisper1_board_chunk1 |
    And the configuration file chooses the Kleia toolkit for transcription
    Then the recording "meeting.mov" attached next is transcribed by "kleia_toolkit", the transcript naming it
    And the toolkit gateway received "Uploads/Begin", "Uploads/Append", "Transcription/Submit", "Jobs/Watch" and "Jobs/Ack", in that order, without credential
    And the uploads were FLAC files of 16 kHz mono, lasting in order:
      | seconds |
      | 1500    |
    And no upload holds the bytes of "meeting.mov"
    And the toolkit gateway keeps no recording

  Scenario: a recording is transcribed through an upload and a job
    Given no ffmpeg is installed on the system
    And the Kleia toolkit answers in order:
      | answer           |
      | whisper1_memo_6s |
    And the configuration file chooses the Kleia toolkit for transcription
    When Kleia transcribes the recording "memo.mp3" attached next, limited to 15 minutes
    Then the transcript Kleia got has the segments:
      | start | end | text           |
      | 0.0   | 2.5 | Hello everyone |
      | 2.5   | 6.0 | Let us begin   |
    And the upload was begun for a recording of 96 KiB
    And the toolkit's gateway at "127.0.0.1:8765" transcribed it, its speaches receiving 1 request for the model "deepdml/faster-whisper-large-v3-turbo-ct2", with no credential

  Scenario: an MP3 recording goes to the gateway as it is
    Given a system ffmpeg is installed
    And the Kleia toolkit answers in order:
      | answer           |
      | whisper1_memo_6s |
    And the configuration file chooses the Kleia toolkit for transcription
    Then the recording "memo.mp3" attached next is transcribed by "kleia_toolkit", the transcript naming it
    And the upload was the bytes of "memo.mp3" as they are, named as a "mp3" file

  Scenario: a recording over the duration limit fails as on this computer, even without ffmpeg here
    Given no ffmpeg is installed on the system
    And the user has "lecture.mp3", an MP3 recording of 20 minutes, 18 MiB
    And the Kleia toolkit answers in order:
      | answer                   |
      | whisper1_interview_20min |
    And the configuration file chooses the Kleia toolkit for transcription
    When Kleia transcribes the recording "lecture.mp3" attached next, limited to 15 minutes
    Then the transcription fails as audio too long, with no code of its own: an attachment says "attachment.too_long"
    And no transcript text is returned
    And the toolkit gateway keeps no recording

  Scenario: a recording over the gateway's audio limit is too large, and nothing is uploaded
    Given no ffmpeg is installed on the system
    And the toolkit gateway takes recordings of at most 64 KiB
    And the configuration file chooses the Kleia toolkit for transcription
    When Kleia transcribes the recording "memo.mp3" attached next
    Then the transcription is refused with the code "transcription.file_too_large" and the parameters "limit=1; source=provider"
    And the failure is still a failure of the transcription
    And the toolkit gateway received no "Uploads/Append"
    And nothing was sent to the transcription provider

  Scenario: a model saved with the toolkit's choice is ignored, the gateway's own model transcribes
    Given no ffmpeg is installed on the system
    And the Kleia toolkit answers in order:
      | answer           |
      | whisper1_memo_6s |
    And the configuration file chooses the model "Systran/faster-whisper-small" of "kleia_toolkit" for transcription
    When Kleia transcribes the recording "memo.mp3" attached next, limited to 15 minutes
    Then the transcript Kleia got has the segments:
      | start | end | text           |
      | 0.0   | 2.5 | Hello everyone |
      | 2.5   | 6.0 | Let us begin   |
    And the toolkit's gateway at "127.0.0.1:8765" transcribed it, its speaches receiving 1 request for the model "deepdml/faster-whisper-large-v3-turbo-ct2", with no credential
    And the toolkit gateway keeps no recording

  Scenario: a recording the toolkit takes too long on reaches the cap, and its job is cancelled
    Given no ffmpeg is installed on the system
    And the toolkit's speaches never answers
    And the configuration file chooses the Kleia toolkit for transcription
    When Kleia transcribes the recording "memo.mp3" attached next, limited to 1 second
    Then the transcription is refused with the code "settings.provider_timeout" and the parameters "capability=transcription; id=kleia_toolkit"
    And the toolkit gateway was asked to cancel the job, and keeps no recording
    And the toolkit gateway received no "Jobs/Ack"

  Scenario: the dictation through the toolkit is unchanged
    Given the Kleia toolkit answers in order:
      | answer           |
      | whisper1_memo_6s |
    And the configuration file chooses the Kleia toolkit for transcription
    When the user dictates "memo.mp3"
    Then the dictation types "Hello everyone Let us begin"
    And the toolkit gateway received "Uploads/Begin", "Uploads/Append", "Transcription/Submit", "Jobs/Watch" and "Jobs/Ack", in that order, without credential

  Scenario: an OpenAI-compatible provider still gets WAV chunks
    Given a system ffmpeg is installed
    And the user has "board.wav", a WAV recording of 25 minutes, 46 MiB
    And the Kleia toolkit answers in order:
      | answer                |
      | whisper1_board_chunk1 |
      | whisper1_board_chunk2 |
      | whisper1_board_chunk3 |
    And the configuration file chooses the model "whisper-1" of "openai" for transcription
    And the configuration file holds the consent to send recordings to "https://openai.replay.invalid/v1"
    Then the recording "board.wav" attached next is transcribed by "openai", the transcript naming it
    And the uploads were WAV files of 16 kHz mono, lasting in order:
      | seconds |
      | 600     |
      | 600     |
      | 300     |
    And the toolkit gateway received no call

  Scenario: an outdated toolkit is reported, and the recording is not uploaded
    Given the toolkit address is an old Kleia toolkit of API revision 0
    And the configuration file chooses the Kleia toolkit for transcription
    When Kleia transcribes the recording "memo.mp3" attached next
    Then the transcription is refused with the code "settings.toolkit_outdated" and the parameters "found=0; id=kleia_toolkit; required=1"
    And the old toolkit received only "kleia.toolkit.v1.Toolkit/Info" calls, without credential
