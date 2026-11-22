# language: en
@E16-3
Feature: Embedded llama-server runtime
  Kleia embeds llama-server (llama.cpp) and the shared libraries it loads,
  one archive per target, with the SHA-256 of every file. On first use the
  archive is extracted into Kleia's data folder; every file is checked
  before each start, and a file that no longer matches is extracted again.

  The server runs only while embeddings are needed: it starts on the first
  request, is ready once /health answers, and stops after an idle delay
  (one minute by default). It listens only on 127.0.0.1, behind a random
  key, and never downloads anything (--offline). A crash is restarted on
  the next request, and no server survives Kleia, even when Kleia crashes.

  The scenarios run a fake server with the same flags and endpoints, never
  the real binary.

  Background:
    Given the build embeds a llama-server runtime

  Scenario: the runtime is extracted on first use and matches its manifest
    When an embedding request needs the server
    Then the runtime is extracted into the data folder, in a folder named after its build
    And every file of the runtime matches its manifest

  Scenario: a runtime file that no longer matches is extracted again before the server starts
    Given the runtime was extracted and its server executable was modified since
    When an embedding request needs the server
    Then every file of the runtime matches its manifest
    And the server answers the embedding request

  Scenario: the server starts on the first request and is ready once /health answers
    Given the server takes 200 milliseconds to load its model
    Then no server is running
    When an embedding request needs the server
    Then the server answers the embedding request
    And the server was started 1 time

  Scenario: the server listens only locally, behind a random key, offline
    When an embedding request needs the server
    Then the server listens on 127.0.0.1
    And a request without the key is refused
    And the server runs with "--offline" and "--embeddings"
    And the key is not on the server's command line

  Scenario: the server stops after the idle delay and starts again on the next request
    Given an idle delay of 200 milliseconds
    When an embedding request needs the server
    And no request comes for 600 milliseconds
    Then no server is running
    When an embedding request needs the server
    Then the server answers the embedding request
    And the server was started 2 times

  Scenario: a crashed server is restarted on the next request
    Given the server crashes after its first embedding
    When an embedding request needs the server
    And the server crashes
    And an embedding request needs the server
    Then the server answers the embedding request
    And the server was started 2 times

  Scenario: no server survives a crash of Kleia
    Given Kleia runs the server through its supervisor
    When Kleia crashes
    Then the server is gone within 5 seconds

  Scenario: a build without the runtime reports it missing
    Given the build embeds no llama-server runtime
    When an embedding request needs the server
    Then the request fails because the runtime is missing
