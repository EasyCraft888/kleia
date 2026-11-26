# language: en
@E38-3
Feature: Transcription in the settings
  The "Transcription" section chooses who transcribes the recordings
  attached to a message and the dictation: one choice for both (ADR 0057).
  It offers the configured OpenAI-compatible providers, with a model, or
  none: with no provider chosen, the section says that nothing is
  transcribed (E38-16).
  A provider the sound leaves the computer for asks for the user's consent
  before the choice is saved; a provider on this computer or marked trusted
  does not. What the consent says depends on the system ffmpeg: with it,
  only the sound of a recording or a video is sent; without it, the audio or
  video file is sent as it is. The section says whether a system ffmpeg was
  found, and, when it was not, the size over which a recording is refused.
  A choice Kleia cannot transcribe with (a provider no longer configured,
  a consent to give again) stays shown, marked unavailable, with a notice.

  Background:
    Given the configured providers "openai" (remote) and "lmstudio" (on this computer)

  Scenario: the section offers no provider and the configured providers, for the attachments and the dictation
    Given a system ffmpeg was found
    When I open the section "Transcription"
    Then the provider picker offers "None", "openai" and "lmstudio"
    And the section shows "Recordings you attach and your dictation are transcribed by this choice."
    And the section shows "A system ffmpeg was found."

  @E38-16
  Scenario: with no provider chosen, the section says nothing is transcribed
    When I open the section "Transcription"
    Then the provider picker shows "None"
    And the section shows "No provider is chosen: the recordings you attach and your dictation aren’t transcribed."

  @E38-16
  Scenario: once a provider is chosen, the section no longer says nothing is transcribed
    Given the transcription choice is "lmstudio" with the model "whisper-large-v3"
    When I open the section "Transcription"
    Then the provider picker shows "lmstudio"
    And the section does not show "No provider is chosen: the recordings you attach and your dictation aren’t transcribed."

  Scenario: choosing a remote provider asks for the consent, which says only the sound is sent
    Given a system ffmpeg was found
    And I opened the section "Transcription"
    When I choose the provider "openai" with the model "whisper-1" and click "Save"
    Then the dialog "Send your recordings to openai?" says "The sound of your recordings and of your dictation is sent to openai. The picture of a video stays on this computer."
    And the transcription choice is not saved yet

  Scenario: without a system ffmpeg, the section says large recordings are refused and the consent says the file is sent
    Given no system ffmpeg was found, with an upload limit of 25 MiB
    And I opened the section "Transcription"
    When I choose the provider "openai" with the model "whisper-1" and click "Save"
    Then the section shows "No system ffmpeg found: recordings over 25 MiB will be refused with this provider."
    And the dialog "Send your recordings to openai?" says "The audio or video file of your recordings and of your dictation is sent to openai."

  Scenario: confirming the consent saves the choice
    Given a system ffmpeg was found
    And I opened the section "Transcription"
    And I chose the provider "openai" with the model "whisper-1" and clicked "Save"
    When I click "Send to openai"
    Then the transcription choice "openai" / "whisper-1" is saved

  Scenario: a provider on this computer or marked trusted is saved without asking
    Given a system ffmpeg was found
    And I opened the section "Transcription"
    When I choose the provider "lmstudio" with the model "whisper-large-v3" and click "Save"
    Then no dialog asks for a consent
    And the transcription choice "lmstudio" / "whisper-large-v3" is saved

  Scenario: a chosen provider that is no longer configured is shown as unavailable
    Given the transcription choice is "gone" with the model "whisper-1", which Kleia cannot transcribe with
    When I open the section "Transcription"
    Then the provider picker shows "gone (unavailable)"
    And the section shows "The chosen provider gone can’t transcribe for now: choose a provider again."
