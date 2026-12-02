# language: en
@F11-3
Feature: The assistant runs Python and reads the result
  The model writes Python to work something out. Kleia runs it in a fresh
  interpreter with no disk, no network, no command and no access to Kleia,
  and returns what it printed, its result or its error (ADR 0087). The
  engine of these scenarios is the frontend's queue, driven by a stand-in
  for the frontend.

  Background:
    Given the code engine is listening

  Scenario: the model reads what the code printed and its result
    Given the engine answers "print(sum(range(10)))" with the output "45" and the result "None"
    When the model runs the code "print(sum(range(10)))"
    Then the model reads the run "[output]\n45"
    And the engine ran the code with the caps of 120 s, 1024 MiB and 64 KiB

  Scenario: the run is journaled without its output
    Given the engine answers "print('secret figure: 1234')" with the output "secret figure: 1234" and the result ""
    When the model runs the code "print('secret figure: 1234')"
    Then the journal keeps the digest of the code and the outcome "ok"
    And the journal holds no "1234"

  Scenario: the call goes through the user's rules
    Given the user forbids "code.run"
    When the model runs the code "1 + 1"
    Then the call is refused
    And the engine received 0 runs

  Scenario: a library that is not bundled is an error the model reads
    Given the engine answers "import requests" with the error "ModuleNotFoundError: No module named 'requests'"
    When the model runs the code "import requests"
    Then the call succeeds
    And the model reads the run "No module named 'requests'"

  Scenario Outline: a run past a cap ends with its error code
    Given the engine ends "<code>" with the outcome "<outcome>"
    When the model runs the code "<code>"
    Then the call fails with the code "<error>"

    Examples:
      | code                       | outcome      | error             |
      | while True: pass           | timeout      | code.timeout      |
      | x = bytearray(2**31)       | memory       | code.memory       |
      | while True: print('a')     | output_limit | code.output_limit |

  Scenario: a run stopped with the answer is destroyed before the call returns
    Given the engine never finishes "while True: pass"
    When the model runs the code "while True: pass" and the user stops the answer during the run
    Then the engine was asked to destroy the interpreter
    And the call ended only after the interpreter was destroyed

  Scenario: the runs of one message are capped
    When the model runs the code "1" 11 times in one message
    Then the engine received 10 runs
    And the last call fails with the code "code.runs_exhausted"

  Scenario: an engine that cannot start
    Given the engine cannot start an interpreter
    When the model runs the code "1"
    Then the call fails with the code "code.engine_unavailable"

  Scenario: no engine listening
    Given no code engine is listening
    When the model runs the code "1"
    Then the call fails with the code "code.engine_unavailable"
