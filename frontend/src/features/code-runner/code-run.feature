# language: en
@F11-3
Feature: Python runs in the thread
  The assistant writes Python to work something out. The engine runs each
  run the core queues in a fresh interpreter and hands the result back;
  the thread shows the code and what it returned.

  Scenario: the block shows the code and what it printed
    Given a Python run of "print(6 * 7)" that printed "42"
    Then the block shows the code "print(6 * 7)"
    And the block shows the output "42"

  Scenario: the block shows the value of the last expression
    Given a Python run of "6 * 7" that returned "42"
    Then the block shows the result "42"

  Scenario: the block shows the code's error
    Given a Python run of "import requests" that failed with "ModuleNotFoundError: No module named 'requests'"
    Then the block shows the error "ModuleNotFoundError: No module named 'requests'"

  Scenario: a run that printed nothing says so
    Given a Python run of "x = 1" that printed nothing
    Then the block says "The code printed nothing and returned nothing."

  Scenario Outline: a run stopped at a cap explains itself
    Given a run failed with the code "<code>" and the parameter <name> = "<value>"
    Then the error reads "<message>"

    Examples:
      | code                    | name    | value | message                                                    |
      | code.timeout            | seconds | 120   | The code ran longer than 120 s and was stopped.            |
      | code.memory             | mib     | 1024  | The code needed more than the 1024 MiB it may use.         |
      | code.output_limit       | kib     | 64    | The code printed more than 64 KiB and was stopped.         |
      | code.runs_exhausted     | max     | 10    | The 10 code runs allowed for one message were used.        |
      | code.engine_unavailable | none    |       | Python could not start on this computer.                   |

  Scenario: the engine runs a queued run and hands its result back
    Given the core queues the run "r1" of "print(1)"
    When the engine takes it and Python prints "1"
    Then the result of "r1" is handed back with the output "1"

  Scenario: the engine destroys the interpreter of a run the core stops
    Given the core queues the run "r1" of "while True: pass"
    And the engine is running it
    When the core stops "r1"
    Then the engine says "r1" is stopped, and hands back no result
