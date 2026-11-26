# language: en
@E38-2
Feature: Remote transcription on an OpenAI-compatible provider
  Kleia can transcribe a recording on a provider of the settings that
  speaks the OpenAI audio API (OpenAI whisper-1 and gpt-4o-transcribe,
  Groq): the recording goes to <address>/audio/transcriptions of the
  provider, with the chosen model and the provider's key from the keychain.

  A recording the provider takes as it is (flac, m4a, mp3, mp4, mpeg, mpga,
  ogg, wav or webm, recognised from its bytes, never from its name) and no
  larger than the upload limit (25 MiB by default) is sent as it is, in one
  request. Any other recording needs a system ffmpeg: it decodes the sound
  alone to 16 kHz mono WAV, which is cut into chunks of at most 10 minutes,
  sent one after another, and the answers are merged with the true offset
  of each chunk in the recording. Without a system ffmpeg such a recording
  is refused before anything is sent.

  Kleia asks for timed segments (verbose_json). A model that only answers
  plain text (json) is asked for it once per transcription, and each upload
  becomes one segment timed by its place in the recording. Provider
  failures keep the errors of the transcription and the settings codes of
  the provider; nothing is retried, nor sent to another provider.

  The scenarios drive the transcription port of the remote adapter. The
  provider is replayed, one answer per request and in order, from cassettes
  hand-written from the documented API shapes (to be replaced by
  recordings). The system ffmpeg is a fake program locator and runner that
  writes silent 16 kHz mono WAV as long as the recording. No network, no
  real ffmpeg, no audio file in the repository.

  Scenario: a recording under the limit is sent as is, in one request
    Given the transcription runs on the model "whisper-1" of the OpenAI-compatible provider "openai", whose key "sk-test" is in the keychain
    And a system ffmpeg is installed
    And the user has "memo.mp3", an MP3 recording of 6 seconds, 96 KiB
    And the provider answers in order:
      | answer             |
      | whisper1_memo_6s   |
    When Kleia transcribes "memo.mp3" on the provider
    Then the transcription provider received 1 request at "/v1/audio/transcriptions", authorised with "sk-test", for the model "whisper-1"
    And the upload was the bytes of "memo.mp3" as they are, named as a "mp3" file
    And every upload asked for "verbose_json"
    And the transcript Kleia got has the segments:
      | start | end | text           |
      | 0.0   | 2.5 | Hello everyone |
      | 2.5   | 6.0 | Let us begin   |
    And the transcript Kleia got says the language is "en" and lasts 6 seconds

  Scenario: a 25-minute WAV over the limit is split by the system ffmpeg and the segment times follow the original file
    Given the transcription runs on the model "whisper-1" of the OpenAI-compatible provider "openai", whose key "sk-test" is in the keychain
    And a system ffmpeg is installed
    And the user has "board.wav", a WAV recording of 25 minutes, 46 MiB
    And the provider answers in order:
      | answer                |
      | whisper1_board_chunk1 |
      | whisper1_board_chunk2 |
      | whisper1_board_chunk3 |
    When Kleia transcribes "board.wav" on the provider
    Then the transcription provider received 3 requests at "/v1/audio/transcriptions", authorised with "sk-test", for the model "whisper-1"
    And the uploads were WAV files of 16 kHz mono, lasting in order:
      | seconds |
      | 600     |
      | 600     |
      | 300     |
    And every upload asked for "verbose_json"
    And the transcript Kleia got has the segments:
      | start  | end    | text                          |
      | 0.0    | 4.0    | Good morning, everyone.       |
      | 596.0  | 600.0  | Let us look at the budget.    |
      | 600.0  | 605.5  | The first item is the rent.   |
      | 1201.5 | 1206.0 | Thank you, see you next week. |
    And the transcript Kleia got says the language is "en" and lasts 1500 seconds
    And the progress rose once per chunk sent: 33, 66 then 100 percent

  Scenario: a video in a format the provider does not take is sent as its decoded sound alone
    Given the transcription runs on the model "whisper-1" of the OpenAI-compatible provider "openai", whose key "sk-test" is in the keychain
    And a system ffmpeg is installed
    And the user has "meeting.mov", a MOV video of 2 minutes, 3 MiB
    And the provider answers in order:
      | answer                 |
      | whisper1_meeting_2min  |
    When Kleia transcribes "meeting.mov" on the provider
    Then the transcription provider received 1 request at "/v1/audio/transcriptions", authorised with "sk-test", for the model "whisper-1"
    And the uploads were WAV files of 16 kHz mono, lasting in order:
      | seconds |
      | 120     |
    And no upload holds the bytes of "meeting.mov"
    And the transcript Kleia got says the language is "en" and lasts 120 seconds

  Scenario: without a system ffmpeg, a recording over the limit is refused with the limit before anything is sent
    Given the transcription runs on the model "whisper-1" of the OpenAI-compatible provider "openai", whose key "sk-test" is in the keychain
    And no ffmpeg is installed on the system
    And the user has "lecture.mp3", an MP3 recording of 40 minutes, 37 MiB
    When Kleia transcribes "lecture.mp3" on the provider
    Then the transcription is refused with the code "transcription.file_too_large" and the parameters "limit=25"
    And nothing was sent to the transcription provider

  Scenario: without a system ffmpeg, a format the provider does not take is refused with its format before anything is sent
    Given the transcription runs on the model "whisper-1" of the OpenAI-compatible provider "openai", whose key "sk-test" is in the keychain
    And no ffmpeg is installed on the system
    And the user has "meeting.mov", a MOV video of 2 minutes, 3 MiB
    When Kleia transcribes "meeting.mov" on the provider
    Then the transcription is refused with the code "transcription.format_unsupported" and the parameters "format=mov"
    And nothing was sent to the transcription provider

  Scenario: a model without timed segments is asked for plain text once, and each chunk is one segment timed by the chunk
    Given the transcription runs on the model "gpt-4o-transcribe" of the OpenAI-compatible provider "openai", whose key "sk-test" is in the keychain
    And a system ffmpeg is installed
    And the user has "board.wav", a WAV recording of 25 minutes, 46 MiB
    And the provider answers in order:
      | answer                         |
      | gpt4o_response_format_refused  |
      | gpt4o_board_chunk1             |
      | gpt4o_board_chunk2             |
      | gpt4o_board_chunk3             |
    When Kleia transcribes "board.wav" on the provider
    Then the transcription provider received 4 requests at "/v1/audio/transcriptions", authorised with "sk-test", for the model "gpt-4o-transcribe"
    And the first upload asked for "verbose_json" and every later one for "json"
    And the transcript Kleia got has the segments:
      | start  | end    | text                                                   |
      | 0.0    | 600.0  | Good morning, everyone. Let us look at the budget.     |
      | 600.0  | 1200.0 | The first item is the rent.                            |
      | 1200.0 | 1500.0 | Thank you, see you next week.                          |
    And the transcript Kleia got says the language is "" and lasts 1500 seconds

  Scenario: a requested language is sent to the provider, and the language it names is kept as its code
    Given the transcription runs on the model "whisper-large-v3-turbo" of the OpenAI-compatible provider "groq", whose key "gsk-test" is in the keychain
    And the user has "memo.m4a", an M4A recording of 6 seconds, 96 KiB
    And the user asks for the language "fr"
    And the provider answers in order:
      | answer          |
      | groq_memo_fr    |
    When Kleia transcribes "memo.m4a" on the provider
    Then the transcription provider received 1 request at "/openai/v1/audio/transcriptions", authorised with "gsk-test", for the model "whisper-large-v3-turbo"
    And every upload asked for the language "fr"
    And the transcript Kleia got has the segments:
      | start | end | text               |
      | 0.0   | 3.1 | Bonjour à tous.    |
      | 3.1   | 6.2 | Commençons.        |
    And the transcript Kleia got says the language is "fr" and lasts 6 seconds

  Scenario: with a system ffmpeg, a recording longer than the limit is refused before anything is sent
    Given the transcription runs on the model "whisper-1" of the OpenAI-compatible provider "openai", whose key "sk-test" is in the keychain
    And a system ffmpeg is installed
    And the transcription is limited to 15 minutes
    And the user has "board.wav", a WAV recording of 25 minutes, 46 MiB
    When Kleia transcribes "board.wav" on the provider
    Then the transcription fails as audio too long
    And nothing was sent to the transcription provider

  Scenario: without a system ffmpeg, a recording the provider finds longer than the limit gives no transcript
    Given the transcription runs on the model "whisper-1" of the OpenAI-compatible provider "openai", whose key "sk-test" is in the keychain
    And no ffmpeg is installed on the system
    And the transcription is limited to 15 minutes
    And the user has "interview.mp3", an MP3 recording of 20 minutes, 18 MiB
    And the provider answers in order:
      | answer                   |
      | whisper1_interview_20min |
    When Kleia transcribes "interview.mp3" on the provider
    Then the transcription provider received 1 request at "/v1/audio/transcriptions", authorised with "sk-test", for the model "whisper-1"
    And the transcription fails as audio too long
    And no transcript text is returned

  Scenario: stopping the transcription stops the chunks not sent yet
    Given the transcription runs on the model "whisper-1" of the OpenAI-compatible provider "openai", whose key "sk-test" is in the keychain
    And a system ffmpeg is installed
    And the user has "board.wav", a WAV recording of 25 minutes, 46 MiB
    And the provider answers in order:
      | answer                |
      | whisper1_board_chunk1 |
      | whisper1_board_chunk2 |
      | whisper1_board_chunk3 |
    When Kleia transcribes "board.wav" on the provider and the user stops it while the chunk 2 is being sent
    Then the transcription ends as cancelled, without an error code
    And the transcription provider received 2 requests at "/v1/audio/transcriptions", authorised with "sk-test", for the model "whisper-1"

  Scenario Outline: a provider that refuses the transcription with <status> gives the code <code>, and nothing is retried
    Given the transcription runs on the model "whisper-1" of the OpenAI-compatible provider "openai", whose key "sk-test" is in the keychain
    And the user has "memo.mp3", an MP3 recording of 6 seconds, 96 KiB
    And the provider answers in order:
      | answer   |
      | <answer> |
    When Kleia transcribes "memo.mp3" on the provider
    Then the transcription is refused with the code "<code>" and the parameters "<parameters>"
    And the failure is still a failure of the transcription
    And the transcription provider received 1 request at "/v1/audio/transcriptions", authorised with "sk-test", for the model "whisper-1"

    Examples:
      | status | answer    | code                           | parameters                          |
      | 401    | error_401 | settings.provider_unauthorized | id=openai                           |
      | 403    | error_403 | settings.provider_unauthorized | id=openai                           |
      | 404    | error_404 | settings.provider_unsupported  | id=openai; capability=transcription |
      | 405    | error_405 | settings.provider_unsupported  | id=openai; capability=transcription |
      | 413    | error_413 | transcription.file_too_large   | limit=25; source=provider           |

  Scenario Outline: a provider that fails with <failure> gives the transcription error <outcome>, and nothing is retried
    Given the transcription runs on the model "whisper-1" of the OpenAI-compatible provider "openai", whose key "sk-test" is in the keychain
    And the user has "memo.mp3", an MP3 recording of 6 seconds, 96 KiB
    And the provider answers in order:
      | answer   |
      | <answer> |
    When Kleia transcribes "memo.mp3" on the provider
    Then the transcription fails as <outcome>
    And the transcription provider received 1 request at "/v1/audio/transcriptions", authorised with "sk-test", for the model "whisper-1"

    Examples:
      | failure                      | answer                  | outcome              |
      | 404 for an unknown model     | error_404_model_unknown | unavailable          |
      | 400 on the language          | error_400_language      | language unsupported |
      | 400 on anything else         | error_400_other         | unavailable          |
      | 429                          | error_429               | unavailable          |
      | 503                          | error_503               | unavailable          |
      | an answer that is not JSON   | error_200_not_json      | unavailable          |

  Scenario Outline: a provider that cannot be used is refused with <code> before anything is sent
    Given the transcription runs on the model "whisper-1" of the OpenAI-compatible provider "openai", whose key "sk-test" is in the keychain
    And <situation>
    And the user has "memo.mp3", an MP3 recording of 6 seconds, 96 KiB
    When Kleia transcribes "memo.mp3" on the provider
    Then the transcription is refused with the code "<code>" and the parameters "<parameters>"
    And nothing was sent to the transcription provider

    Examples:
      | situation                                             | code                          | parameters                          |
      | the key of the provider is not in the keychain        | settings.provider_key_missing | id=openai                           |
      | the provider does not answer at its address           | settings.provider_unreachable | id=openai                           |
      | the provider "openai" is of the kind "anthropic"      | settings.provider_unsupported | id=openai; capability=transcription |
      | the provider "openai" has no address                  | settings.provider_unsupported | id=openai; capability=transcription |

  # E38-3 (ADR 0057, privacy): when a system ffmpeg is there, the picture of
  # a video never leaves the computer. A video is decoded to its sound alone,
  # even in a format the provider takes as it is (mp4, webm); only without a
  # system ffmpeg is an accepted video sent as it is, which the consent of
  # the Transcription section says.

  @E38-3
  Scenario: with a system ffmpeg, a video in a format the provider takes as it is is still sent as its sound alone
    Given the transcription runs on the model "whisper-1" of the OpenAI-compatible provider "openai", whose key "sk-test" is in the keychain
    And a system ffmpeg is installed
    And the user has "meeting.mp4", an MP4 video of 2 minutes, 3 MiB
    And the provider answers in order:
      | answer                |
      | whisper1_meeting_2min |
    When Kleia transcribes "meeting.mp4" on the provider
    Then the transcription provider received 1 request at "/v1/audio/transcriptions", authorised with "sk-test", for the model "whisper-1"
    And the uploads were WAV files of 16 kHz mono, lasting in order:
      | seconds |
      | 120     |
    And no upload holds the bytes of "meeting.mp4"
    And the transcript Kleia got says the language is "en" and lasts 120 seconds
