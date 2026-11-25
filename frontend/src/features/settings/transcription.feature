# language: en
@E13-6
Feature: Transcription settings
  The user chooses the size of the speech model and the language of the
  speech, and downloads the model, with its progress and a cancel. Kleia
  never downloads it by itself.

  Scenario: the user chooses a larger model
    Given the transcription settings use the "small" model
    When I choose the speech model "Medium (accurate)"
    Then the transcription settings are saved with the "medium" model

  Scenario: the user downloads the speech model and follows its progress
    Given the speech model "small" is not downloaded, 488 MB from "huggingface.co"
    Then the section says the model is not downloaded yet
    When I click "Download"
    And the download reaches 40 %
    Then the progress reads "Downloading… 40 %"
    When the download is done
    Then the section says the model is on this computer

  Scenario: the user sets the language of the speech
    Given the transcription settings use the "small" model
    When I type the language "fr" and save
    Then the transcription settings are saved with the language "fr"
