# language: en
@E20-1
Feature: Sandboxed process contract
  A sandboxed process is started through one port, whose fake records each
  start without spawning anything. Four stable error codes tell a caller why a
  sandbox could not start, each with an English and a French message.

  Background:
    Given a sandbox fake

  Scenario: a start is recorded with what the caller asked for, and nothing is spawned
    When the caller starts the sandbox with the executable "/nonexistent/llama-server", the arguments "--ctx-size 4096", the model "/models/embed.gguf" and the scratch folder "/tmp/scratch"
    Then the start succeeds
    And the fake recorded 1 start
    And the recorded start has the executable "/nonexistent/llama-server", the arguments "--ctx-size 4096", the model "/models/embed.gguf" and the scratch folder "/tmp/scratch"
    And the run gives an endpoint and an empty token

  Scenario: stopping a run is recorded
    Given the caller started the sandbox with the executable "/nonexistent/llama-server"
    When the caller stops the run
    Then the fake recorded 1 stop

  Scenario: a start refused by the sandbox reaches the caller as a code
    Given the sandbox fails to start with the error code "sandbox.model_missing"
    When the caller starts the sandbox with the executable "/nonexistent/llama-server", the arguments "", the model "/models/missing.gguf" and the scratch folder "/tmp/scratch"
    Then the start fails with the error code "sandbox.model_missing"
    And the fake recorded 1 start

  Scenario: an unavailable sandbox names the operating system
    Given the sandbox fails to start with the error code "sandbox.unavailable" and the parameter "os" = "linux"
    When the caller starts the sandbox with the executable "/nonexistent/llama-server", the arguments "", the model "/models/embed.gguf" and the scratch folder "/tmp/scratch"
    Then the start fails with the error code "sandbox.unavailable"
    And the start error parameter "os" is "linux"

  Scenario Outline: each sandbox error code is in the catalogue, in English and in French
    Then the catalogue contains the error code "<code>"
    And the error code "<code>" has an "en" and a "fr" translation

    Examples:
      | code                       |
      | sandbox.unavailable        |
      | sandbox.executable_missing |
      | sandbox.model_missing      |
      | sandbox.model_protected    |
