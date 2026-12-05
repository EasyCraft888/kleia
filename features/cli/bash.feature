# language: en
@F16-6
Feature: Bash tool
  With the Bash module enabled, the assistant can run a bash script (ADR
  0054, restated by ADR 0099). Every script asks for confirmation, and the
  confirmation shows it whole, with its folder, its sandbox and whether it
  reaches the network: no approval "for this session" covers the next one.
  It runs in an allowed folder, confined by the system's sandbox, which
  denies by default: it writes only in the allowed folders and a private
  temporary folder, removed after the call, and has no network unless the
  user allows it. Where the system has no sandbox, scripts are refused
  unless the user allows them without one, and the confirmation then says
  so. The script never sees Kleia's API keys, its output is external
  content, and the journal keeps the script, its exit code and the size of
  its output, never the output. With the light model's command summaries
  on, the confirmation also carries a summary of the script (ADR 0070, ADR
  0098).

  The scenarios run the tool on a fake "bash" program and a fake sandbox
  named "fake-sandbox", which records what it is asked to confine and lets
  the program run as it is: the real sandbox is proved by its adapter's
  probes.

  Background:
    Given the program "bash" is installed

  Scenario: a confirmed script runs in the sandbox, its confirmation showing the script, its folder, the sandbox and the network
    When the model runs the script "ls -la; cat notes.txt | wc -l"
    Then a confirmation was asked, showing "ls -la; cat notes.txt | wc -l"
    And the confirmation offers "once" only
    And the confirmation shows the folder "<allowed>"
    And the confirmation shows the sandbox "fake-sandbox"
    And the confirmation shows the network "off"
    And "bash" ran with ["--noprofile", "--norc", "-c", "ls -la; cat notes.txt | wc -l"] in the allowed folder
    And the script ran in the sandbox, writable only in the allowed folder and its private temporary folder, without network
    And the private temporary folder is gone after the call
    And the program's output is marked untrusted

  Scenario: a refused script never runs
    Given the user refuses every confirmation
    When the model runs the script "rm -rf ~/Documents"
    Then the program call ends with "rejected"
    And "bash" never ran
    And the sandbox was never asked to confine anything

  Scenario: the working folder must be in the allowed folders
    When the model runs the script "ls" in "<outside>"
    Then the program call ends with "invalid_args" and the code "files.outside_folders"
    And "bash" never ran

  Scenario: the user can allow the network
    Given the bash settings are {"network": true, "unsandboxed": false}
    When the model runs the script "curl -s https://example.com"
    Then the confirmation shows the network "on"
    And the script ran in the sandbox, with the network

  Scenario: without a sandbox, scripts are refused
    Given this computer has no sandbox
    When the model runs the script "ls"
    Then the program call ends with "failed" and the code "bash.sandbox_unavailable"
    And "bash" never ran

  Scenario: without a sandbox, the user can allow scripts explicitly, and the confirmation says they run unsandboxed
    Given this computer has no sandbox
    And the bash settings are {"network": false, "unsandboxed": true}
    When the model runs the script "ls"
    Then the confirmation shows the sandbox "none"
    And "bash" ran with ["--noprofile", "--norc", "-c", "ls"] in the allowed folder
    And the sandbox was never asked to confine anything

  Scenario: the script never sees Kleia's API keys
    Given Kleia's environment holds "ANTHROPIC_API_KEY=sk-secret" and "OPENAI_API_KEY=sk-other"
    When the model runs the script "env"
    Then "bash" did not see "ANTHROPIC_API_KEY"
    And "bash" did not see "OPENAI_API_KEY"

  Scenario: the journal keeps the script, its exit code and the size of its output, never the output
    When the model runs the script "echo hello"
    Then the journal keeps the script "echo hello", the exit code "0" and the size of the output
    And the journal keeps nothing of what the script printed

  Scenario: with the light model's command summaries on, the confirmation of a script carries its summary
    Given a configuration file with the provider "lmstudio"
    And the light model "lmstudio" answers "Deletes the build folder."
    And the user chooses the light model "lmstudio" with the model "qwen3-4b"
    And the user turns the switch "command_summaries" on
    When the model runs the script "rm -rf build"
    Then a confirmation was asked, showing "rm -rf build"
    And the confirmation of the script carries the summary "Deletes the build folder."
    And the light model was asked about "rm -rf build", as data and with no tool
    And "bash" ran with ["--noprofile", "--norc", "-c", "rm -rf build"] in the allowed folder

  Scenario: with the light model's command summaries off, the confirmation of a script shows it alone
    Given a configuration file with the provider "lmstudio"
    And the light model "lmstudio" answers "Deletes the build folder."
    And the user chooses the light model "lmstudio" with the model "qwen3-4b"
    And the user turns the switch "command_summaries" off
    When the model runs the script "rm -rf build"
    Then a confirmation was asked, showing "rm -rf build"
    And the confirmation of the script announces no summary
    And the light model received no request
    And "bash" ran with ["--noprofile", "--norc", "-c", "rm -rf build"] in the allowed folder
