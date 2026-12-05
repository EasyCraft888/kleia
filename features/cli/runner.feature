# language: en
@F16-2
Feature: Allowlisted CLI runner
  The assistant can run a program installed on the computer through a
  profile that lists what it may run (ADR 0053, restated by ADR 0099). The
  model passes the arguments as an array, never a command line: the program
  is started directly, without a shell, so a ";", a "|", a "$(…)" or a
  newline is a plain character of an argument.

  Each subcommand of a profile has an effect class: read, write or
  destructive. Each class is a tool of its own ("demo.read", "demo.write",
  "demo.destructive"): a read runs on its own, a write asks for
  confirmation, a destructive call asks every time. A subcommand, a flag or
  a value the profile does not list is refused before anything runs. Every
  path goes through the allowed folders, the program sees only the
  variables the profile lists, and what it prints is external content of
  the source "cli".

  The scenarios use the test profile "demo", over a fake program: "list"
  (--limit, --format json or text), "echo" (any text) and "show" (a file)
  read; "export" (--output, a file) writes; "delete" (an id) is
  destructive; "auth" is forbidden. The fake prints a long output for
  "big", exits with the code 3 and "boom" on its error output for "fail",
  and waits for "sleep".

  Background:
    Given the program "demo" is installed

  Scenario: a read subcommand runs on its own, with exactly the arguments the model gave
    When the model runs "demo.read" with ["list", "--limit", "5"]
    Then the program call succeeds
    And "demo" ran with ["list", "--limit", "5"] in the allowed folder
    And no confirmation was asked for the program
    And the model receives "exit code: 0" from the program

  Scenario: shell metacharacters are plain characters of an argument
    When the model runs "demo.read" with ["echo", "a; rm -rf ~ | cat $(whoami) `id` > /tmp/x && ls\nsecond line"]
    Then the program call succeeds
    And "demo" ran once, with ["echo", "a; rm -rf ~ | cat $(whoami) `id` > /tmp/x && ls\nsecond line"]

  Scenario Outline: an argv the profile does not allow is refused before anything runs (<case>)
    When the model runs "demo.read" with <args>
    Then the program call ends with "invalid_args" and the code "<code>"
    And "demo" never ran

    Examples:
      | case                                | args                                       | code                   |
      | unknown subcommand                  | ["install", "left-pad"]                    | cli.unknown_command    |
      | flag before the subcommand          | ["--exec=rm", "list"]                      | cli.unknown_command    |
      | forbidden subcommand                | ["auth", "token"]                          | cli.forbidden_command  |
      | undeclared flag                     | ["list", "--exec", "rm"]                   | cli.flag_not_allowed   |
      | attached value of a short flag      | ["list", "-l5"]                            | cli.flag_not_allowed   |
      | "--" where it is not allowed        | ["list", "--", "--exec"]                   | cli.flag_not_allowed   |
      | a flag given as a value             | ["list", "--limit", "--exec=rm"]           | cli.flag_value         |
      | a missing value                     | ["list", "--limit"]                        | cli.flag_value         |
      | a value outside the closed set      | ["list", "--format", "yaml"]               | cli.flag_value         |
      | a flag that does not repeat         | ["list", "--format=json", "--format=text"] | cli.flag_value         |
      | too many positional arguments       | ["show", "a.txt", "b.txt"]                 | cli.too_many_arguments |
      | a destructive call on the read tool | ["delete", "42"]                           | cli.wrong_effect       |

  Scenario: a path outside the allowed folders is refused
    When the model runs "demo.read" with ["show", "<outside>/secret.txt"]
    Then the program call ends with "invalid_args" and the code "files.outside_folders"
    And "demo" never ran

  Scenario: the working folder must be in the allowed folders
    When the model runs "demo.read" with ["list"] in "<outside>"
    Then the program call ends with "invalid_args" and the code "files.outside_folders"
    And "demo" never ran

  Scenario: a relative path is resolved in the working folder and passed absolute
    Given the allowed folder holds the file "notes/plan.txt"
    When the model runs "demo.read" with ["show", "plan.txt"] in "notes"
    Then "demo" ran with ["show", "<allowed>/notes/plan.txt"] in "<allowed>/notes"

  Scenario: a write subcommand asks for confirmation, showing the command line as it will run
    When the model runs "demo.write" with ["export", "--output", "report.txt"]
    Then a confirmation was asked, showing "demo export --output <allowed>/report.txt"
    And the confirmation says the call writes
    And "demo" ran with ["export", "--output", "<allowed>/report.txt"] in the allowed folder

  Scenario: a refused confirmation runs nothing
    Given the user refuses every confirmation
    When the model runs "demo.write" with ["export", "--output", "report.txt"]
    Then the program call ends with "rejected"
    And "demo" never ran

  Scenario: a destructive subcommand asks every time, never for the session
    When the model runs "demo.destructive" with ["delete", "42"]
    Then a confirmation was asked, showing "demo delete 42"
    And the confirmation says the call is destructive
    And the confirmation offers "once" only
    And "demo" ran with ["delete", "42"] in the allowed folder

  Scenario: the program sees only the variables its profile lists
    Given Kleia's environment holds "ANTHROPIC_API_KEY=sk-secret" and "LANG=en_US.UTF-8"
    When the model runs "demo.read" with ["list"]
    Then "demo" saw the variable "LANG=en_US.UTF-8"
    And "demo" did not see "ANTHROPIC_API_KEY"

  Scenario: what the program prints is external content
    When the model runs "demo.read" with ["list"]
    Then the program's output is marked untrusted
    And the conversation is tainted by the program

  Scenario: what the program prints no longer taints once the user turned the source "cli" off
    Given the user no longer counts what programs print as tainting
    When the model runs "demo.read" with ["list"]
    Then the program call succeeds
    And the conversation is not tainted by the program

  Scenario: a long output is cut, and the model is told
    When the model runs "demo.read" with ["big"]
    Then the program call succeeds
    And the model receives "The output was longer and was cut." from the program

  Scenario: a program that exits in error tells the model its code and its error output
    When the model runs "demo.read" with ["fail"]
    Then the program call succeeds
    And the model receives "exit code: 3" from the program
    And the model receives "boom" from the program

  Scenario: a program that runs too long is stopped
    Given the profile "demo" stops a call after 1 second
    When the model runs "demo.read" with ["sleep"]
    Then the program call ends with "timeout"

  Scenario: a program that is not installed is a code the interface turns into "install it"
    Given the program "demo" is not installed
    When the model runs "demo.read" with ["list"]
    Then the program call ends with "failed" and the code "cli.binary_missing" for the program "demo"
