# language: en
Feature: Bash tool
  With the Bash module enabled, the assistant can run a bash script. Every
  script asks for confirmation, and the confirmation shows it whole: no
  approval "for this session" covers the next one. It runs in an allowed
  folder, confined by the system's sandbox (sandbox-exec on macOS,
  bubblewrap on Linux): it writes only in the allowed folders and a private
  temporary folder, and has no network unless the user allows it. Where the
  system has no sandbox (Windows), scripts are refused unless the user
  allows them without one. The script never sees Kleia's API keys, its
  output is external content, and the journal keeps the script, its exit
  code and the size of its output.

  Background:
    Given the program "bash" is installed

  @E13-3
  Scenario: a script asks for confirmation, showing it whole, every time
    When the model runs the script "ls -la; cat notes.txt | wc -l"
    Then a confirmation was asked, showing "ls -la; cat notes.txt | wc -l"
    And the confirmation offers "once" only
    And the confirmation shows the detail "sandbox" "fake-sandbox"
    And the confirmation shows the detail "network" "off"
    And "bash" ran with ["--noprofile", "--norc", "-c", "ls -la; cat notes.txt | wc -l"] in the allowed folder

  @E13-3
  Scenario: a refused script never runs
    Given the user refuses every confirmation
    When the model runs the script "rm -rf ~/Documents"
    Then the program call ends with "rejected"
    And "bash" never ran

  @E13-3
  Scenario: the script is confined to the allowed folders, without network
    When the model runs the script "touch report.txt"
    Then the script ran in the sandbox, writable only in the allowed folder and its temporary folder, without network

  @E13-3
  Scenario: the user can allow the network
    Given the bash settings are {"network": true, "unsandboxed": false}
    When the model runs the script "curl -s https://example.com"
    Then the confirmation shows the detail "network" "on"
    And the script ran in the sandbox, with the network

  @E13-3
  Scenario: the working folder must be in the allowed folders
    When the model runs the script "ls" in "<outside>"
    Then the program call ends with "invalid_args" and the code "files.outside_folders"
    And "bash" never ran

  @E13-3
  Scenario: without a sandbox, scripts are refused
    Given this computer has no sandbox
    When the model runs the script "ls"
    Then the program call ends with "failed" and the code "bash.sandbox_unavailable"
    And "bash" never ran

  @E13-3
  Scenario: without a sandbox, the user can allow scripts explicitly
    Given this computer has no sandbox
    And the bash settings are {"network": false, "unsandboxed": true}
    When the model runs the script "ls"
    Then the confirmation shows the detail "sandbox" "none"
    And the script ran without a sandbox

  @E13-3
  Scenario: the script never sees Kleia's API keys
    Given Kleia's environment holds "ANTHROPIC_API_KEY=sk-secret" and "OPENAI_API_KEY=sk-other"
    When the model runs the script "env"
    Then "bash" did not see "ANTHROPIC_API_KEY"
    And "bash" did not see "OPENAI_API_KEY"

  @E13-3
  Scenario: the output is external content
    When the model runs the script "cat downloaded.html"
    Then the program's output is marked untrusted
    And the conversation is tainted by the program

  @E13-3
  Scenario: the journal keeps the script, its exit code and the size of its output
    When the model runs the script "echo hello"
    Then the journal keeps the script "echo hello", the exit code "0" and the size of the output

  @E13-27
  Scenario: the confirmation of a script carries a model's summary, in the interface language
    Given the summaries' model answers "Supprime le dossier build."
    And the interface is shown in "fr"
    When the model runs the script "rm -rf build"
    Then a confirmation was asked, showing "rm -rf build"
    And the confirmation carries the summary "Supprime le dossier build."
    And the summaries' model was asked in French about "rm -rf build", as data and with no tool
    And "bash" ran with ["--noprofile", "--norc", "-c", "rm -rf build"] in the allowed folder

  @E13-27
  Scenario: when the summary fails, the confirmation goes on without it
    Given the summaries' model fails
    When the model runs the script "ls"
    Then the confirmation ends up with no summary
    And "bash" ran with ["--noprofile", "--norc", "-c", "ls"] in the allowed folder

  @E13-27
  Scenario: the user can turn the summary off
    Given the user turned off the summary of the commands
    When the model runs the script "ls"
    Then the confirmation announces no summary
    And the summaries' model was never asked
