# language: en
@E16-4
Feature: Embedding model download
  The local embedder needs a model of a few hundred megabytes. Kleia
  downloads it on first use, from a revision pinned in its code, checked by
  SHA-256. The download goes to a temporary file, resumes where it stopped
  after an interruption, reports its progress, and the file is moved into
  the models folder only once its checksum matches: a partial or corrupted
  file is never used.

  The scenarios serve the model from a local HTTP server.

  Scenario: the default model is pinned in the code
    Then the default model is "granite-embedding-311m-multilingual-r2-q8_0", with 768 dimensions
    And its address names a fixed revision and its SHA-256 is fixed

  Scenario: the model is downloaded on first use, with its progress
    Given a model of 1700000 bytes served locally
    When Kleia needs the model
    Then the model is in the models folder and matches its checksum
    And the progress went from 0 to 1700000 bytes of 1700000, never backwards
    And no temporary file is left

  Scenario: an interrupted download resumes where it stopped
    Given a model of 1700000 bytes served locally
    And the connection drops after 500000 bytes
    When Kleia needs the model
    Then the model is not in the models folder
    When Kleia needs the model
    Then the download asked for the bytes from 500000 on
    And the model is in the models folder and matches its checksum

  Scenario: a download that does not match its checksum is never used
    Given a model of 1700000 bytes served locally
    And the checksum pinned for the model is wrong
    When Kleia needs the model
    Then the download fails because the model is corrupted
    And the model is not in the models folder
    And no temporary file is left

  Scenario: a model file modified on disk is downloaded again
    Given a model of 1700000 bytes served locally
    And a model file that does not match its checksum is in the models folder
    When Kleia needs the model
    Then the model is in the models folder and matches its checksum

  Scenario: a server that cannot serve the model makes the download fail
    Given a model of 1700000 bytes served locally
    And the model server answers 503
    When Kleia needs the model
    Then the download fails because the model is unavailable

  @network
  Scenario: the pinned model downloads from Hugging Face
    Given the pinned default model and an empty models folder
    When Kleia needs the model
    Then the model is in the models folder and matches its checksum
