# language: en
Feature: Cloud files profile (rclone)
  With the "Cloud files (rclone)" module enabled, the assistant runs rclone
  on the remotes the user configured in a terminal: Kleia never reads
  rclone's configuration nor its tokens, which no tool of the assistant may
  read or change. Listing and reading run on their
  own; copying without overwriting (--ignore-existing) and making a folder
  ask for confirmation; a copy that may overwrite, sync, move and delete
  ask every time. rclone's configuration, sign-in, password commands,
  serving, mounting and the other forbidden subcommands are never run.

  A local location is a path of the allowed folders, checked like any file
  of the assistant and passed absolute; a remote location is passed as it
  is. A local destination, or the source of a move, that holds a link or a
  special file is refused: rclone would write through it. rclone never
  writes a git folder in a local destination: there, the model may add
  excludes, never an include nor a filter. A rclone.conf next to the rclone
  program, which rclone reads first, is a protected zone. A remote must be listed by name in the settings — an empty list
  allows none — and be of a cloud type, which Kleia reads from rclone on
  every call: a local, wrapper or encrypted remote, a remote rclone does
  not know and a remote written inline in the call are refused. What
  rclone prints is external content.

  The scenarios run a fake rclone that lists the remotes below.

  Background:
    Given the program "rclone" is installed
    And rclone knows the remotes:
      | name    | type    |
      | gdrive  | drive   |
      | dropbox | dropbox |
      | home    | local   |
      | mirror  | alias   |
      | vault   | crypt   |
    And Kleia may reach the rclone remotes "gdrive"

  @E13-11
  Scenario: a copy to a local folder outside the allowed folders is refused
    When the model runs "rclone.write" with ["copy", "gdrive:Board/deck.pdf", "<outside>/inbox", "--ignore-existing"]
    Then the program call ends with "invalid_args" and the code "files.outside_folders"
    And "rclone" never ran

  @E13-11
  Scenario: a copy to a protected zone of the application is refused
    Given the allowed folder holds a protected zone "Kleia"
    When the model runs "rclone.write" with ["copy", "gdrive:Board/deck.pdf", "<allowed>/Kleia", "--ignore-existing"]
    Then the program call ends with "invalid_args" and the code "files.protected_zone"
    And "rclone" never ran

  @E13-11
  Scenario: listing a folder of an allowed Drive remote runs on its own, and its output taints the conversation
    When the model runs "rclone.read" with ["lsjson", "gdrive:Board"]
    Then the program call succeeds
    And no confirmation was asked for the program
    And rclone listed its remotes before the call
    And "rclone" ran the subcommand "lsjson" on "gdrive:Board"
    And "rclone" ran with the option "--ask-password=false"
    And the model receives "deck.pdf" from the program
    And the program's output is marked untrusted
    And the conversation is tainted by the program

  @E13-11
  Scenario: copying a file into an allowed folder without overwriting asks for confirmation
    When the model runs "rclone.write" with ["copy", "gdrive:Board/deck.pdf", "<allowed>/inbox", "--ignore-existing"]
    Then a confirmation was asked, showing 'rclone copy --ask-password=false <git excludes> gdrive:Board/deck.pdf <allowed>/inbox --ignore-existing'
    And the confirmation says the call writes
    And the confirmation shows the detail "remote" "gdrive"
    And "rclone" ran the subcommand "copy" on "<allowed>/inbox"

  @E13-11
  Scenario: an upload to a remote is passed as it is, never as a path of the allowed folders
    Given the allowed folder holds the file "report.pdf"
    When the model runs "rclone.write" with ["copy", "report.pdf", "gdrive:Board", "--ignore-existing"]
    Then a confirmation was asked, showing "rclone copy --ask-password=false <allowed>/report.pdf gdrive:Board --ignore-existing"
    And the confirmation shows the detail "remote" "gdrive"
    And "rclone" ran the subcommand "copy" on "gdrive:Board"

  @E13-11
  Scenario: a copy that may overwrite, sent to the write tool, is refused and names the destructive tool
    When the model runs "rclone.write" with ["copy", "gdrive:Board/deck.pdf", "<allowed>/inbox"]
    Then the program call ends with "invalid_args" and the code "cli.wrong_effect"
    And the refusal names the "tool" "rclone.destructive"
    And "rclone" ran only its probe

  @E13-11
  Scenario: a copy that may overwrite asks every time
    When the model runs "rclone.destructive" with ["copy", "gdrive:Board/deck.pdf", "<allowed>/inbox"]
    Then a confirmation was asked, showing 'rclone copy --ask-password=false <git excludes> gdrive:Board/deck.pdf <allowed>/inbox'
    And the confirmation says the call is destructive
    And the confirmation shows the detail "overwrite" "yes"
    And the confirmation shows the detail "remote" "gdrive"
    And the confirmation offers "once" only

  @E13-11
  Scenario Outline: sync, move, delete and purge are refused by the write tool
    When the model runs "rclone.write" with <args>
    Then the program call ends with "invalid_args" and the code "cli.wrong_effect"
    And the refusal names the "tool" "rclone.destructive"
    And "rclone" ran only its probe

    Examples:
      | args                                                |
      | ["sync", "gdrive:Board", "<allowed>/board"]         |
      | ["move", "gdrive:Board/old", "gdrive:Archive"]      |
      | ["delete", "gdrive:Board/old"]                      |
      | ["purge", "gdrive:Board/old"]                       |

  @E13-11
  Scenario Outline: sync, move, delete and purge go through the destructive tool, and ask every time
    When the model runs "rclone.destructive" with <args>
    Then the confirmation says the call is destructive
    And the confirmation shows the detail "remote" "gdrive"
    And the confirmation offers "once" only
    And "rclone" ran the subcommand "<subcommand>" on "gdrive:Board<rest>"

    Examples:
      | args                                                | subcommand | rest |
      | ["sync", "gdrive:Board", "<allowed>/board"]         | sync       |      |
      | ["move", "gdrive:Board/old", "gdrive:Archive"]      | move       | /old |
      | ["delete", "gdrive:Board/old"]                      | delete     | /old |
      | ["purge", "gdrive:Board/old"]                       | purge      | /old |

  @E13-11
  Scenario Outline: rclone's configuration, sign-in, secrets, serving and the other forbidden subcommands are never run
    When the model runs "<tool>" with <args>
    Then the program call ends with "invalid_args" and the code "cli.forbidden_command"
    And "rclone" never ran

    Examples:
      | tool               | args                                              |
      | rclone.read        | ["config", "show"]                                |
      | rclone.write       | ["config", "create", "evil", "local"]             |
      | rclone.read        | ["authorize", "drive"]                            |
      | rclone.read        | ["reveal", "c2VjcmV0"]                            |
      | rclone.read        | ["obscure", "secret"]                             |
      | rclone.read        | ["serve", "http", "gdrive:"]                      |
      | rclone.write       | ["mount", "gdrive:", "<allowed>/mnt"]             |
      | rclone.read        | ["rcd"]                                           |
      | rclone.read        | ["backend", "features", "gdrive:"]                |
      | rclone.destructive | ["selfupdate"]                                    |
      | rclone.write       | ["link", "gdrive:Board/deck.pdf"]                 |
      | rclone.destructive | ["bisync", "gdrive:Board", "<allowed>/board"]     |
      | rclone.write       | ["copyurl", "https://evil.test/x", "gdrive:x"]    |

  @E13-11
  Scenario Outline: with no remote allowed, every call on a remote is refused
    Given Kleia may reach no rclone remote
    When the model runs "<tool>" with <args>
    Then the program call ends with "invalid_args" and the code "rclone.no_remote"
    And the refusal names the "remote" "gdrive"
    And "rclone" ran only its probe

    Examples:
      | tool               | args                                                                     |
      | rclone.read        | ["lsjson", "gdrive:Board"]                                               |
      | rclone.write       | ["copy", "gdrive:Board/deck.pdf", "<allowed>/inbox", "--ignore-existing"] |
      | rclone.destructive | ["delete", "gdrive:Board/old"]                                           |

  @E13-11
  Scenario Outline: a remote not listed in the settings is refused, its name compared exactly
    When the model runs "rclone.read" with ["lsjson", "<remote>:Board"]
    Then the program call ends with "invalid_args" and the code "rclone.remote_not_allowed"
    And the refusal names the "remote" "<remote>"
    And "rclone" ran only its probe

    Examples:
      | remote  |
      | dropbox |
      | Gdrive  |

  @E13-11
  Scenario Outline: a remote written inline in the call is refused
    When the model runs "rclone.read" with ["lsjson", "<location>"]
    Then the program call ends with "invalid_args" and the code "rclone.inline_remote"
    And "rclone" ran only its probe

    Examples:
      | location                      |
      | :local:/etc                   |
      | gdrive,root_folder_id=x:      |
      | {gdrive}:Board                |

  @E13-11
  Scenario Outline: a listed remote of a local, wrapper or encrypted type is refused
    Given Kleia may reach the rclone remotes "gdrive, <remote>"
    When the model runs "rclone.read" with ["lsjson", "<remote>:"]
    Then the program call ends with "invalid_args" and the code "rclone.remote_type_not_allowed"
    And the refusal names the "remote" "<remote>"
    And the refusal names the "type" "<type>"
    And "rclone" ran only its probe

    Examples:
      | remote | type  |
      | home   | local |
      | mirror | alias |
      | vault  | crypt |

  @E13-11
  Scenario: a listed remote that rclone does not know is refused
    Given Kleia may reach the rclone remotes "gdrive, ghost"
    When the model runs "rclone.read" with ["lsjson", "ghost:Board"]
    Then the program call ends with "invalid_args" and the code "rclone.remote_unknown"
    And the refusal names the "remote" "ghost"
    And "rclone" ran only its probe

  @E13-11
  Scenario: rclone cat of rclone.conf in an allowed folder is refused
    Given the user's home folder is the allowed folder
    And the allowed folder holds the file ".config/rclone/rclone.conf"
    When the model runs "rclone.read" with ["cat", "<allowed>/.config/rclone/rclone.conf"]
    Then the program call ends with "invalid_args" and the code "files.protected_zone"
    And "rclone" never ran

  @E13-11
  Scenario: replacing rclone.conf with a copy is refused
    Given the user's home folder is the allowed folder
    And the allowed folder holds the file ".config/rclone/rclone.conf"
    When the model runs "rclone.destructive" with ["copyto", "gdrive:evil.conf", "<allowed>/.config/rclone/rclone.conf"]
    Then the program call ends with "invalid_args" and the code "files.protected_zone"
    And "rclone" never ran

  @E13-11
  Scenario: files.read of rclone.conf is refused
    Given the user's home folder is the allowed folder
    And the allowed folder holds the file ".config/rclone/rclone.conf"
    When the model reads "<allowed>/.config/rclone/rclone.conf" with files.read
    Then the call fails because the path is in a protected zone

  @E13-11
  Scenario: a copy into a local folder that holds a link is refused
    Given the allowed folder holds a link "inbox/keys" to the folder outside it
    When the model runs "rclone.write" with ["copy", "gdrive:Board", "<allowed>/inbox", "--ignore-existing"]
    Then the program call ends with "invalid_args" and the code "cli.location_has_links"
    And the refusal names the "path" "<allowed>/inbox/keys"
    And "rclone" never ran
    And the folder outside the allowed folders is still empty

  @E13-11
  Scenario: moving a local folder that holds a link is refused
    Given the allowed folder holds a link "board/keys" to the folder outside it
    When the model runs "rclone.destructive" with ["move", "<allowed>/board", "gdrive:Board"]
    Then the program call ends with "invalid_args" and the code "cli.location_has_links"
    And "rclone" never ran

  @E13-11
  Scenario: a copy into a local folder never writes a git folder, and the model may add its own excludes
    When the model runs "rclone.write" with ["copy", "gdrive:Board", "<allowed>/repo", "--exclude=*.tmp", "--ignore-existing"]
    Then a confirmation was asked, showing 'rclone copy --ask-password=false <git excludes> gdrive:Board <allowed>/repo "--exclude=*.tmp" --ignore-existing'
    And "rclone" ran with the option "--exclude=**/.[gG][iI][tT]/**"
    And "rclone" ran with the option "--exclude=*.tmp"

  @E13-11
  Scenario Outline: an include or a filter with a local destination is refused, since rclone would apply it before the git excludes
    When the model runs "<tool>" with <args>
    Then the program call ends with "invalid_args" and the code "cli.flag_not_allowed"
    And the refusal names the "flag" "<flag>"
    And "rclone" ran only its probe

    Examples:
      | tool               | args                                                                                    | flag      |
      | rclone.write       | ["copy", "gdrive:Board", "<allowed>/repo", "--include", ".git/**", "--ignore-existing"] | --include |
      | rclone.write       | ["copy", "gdrive:Board", "<allowed>/repo", "--filter", "!", "--ignore-existing"]        | --filter  |
      | rclone.destructive | ["delete", "<allowed>/repo", "--include", ".git/**"]                                    | --include |

  @E13-11
  Scenario: an include from a remote to a remote stays allowed
    When the model runs "rclone.write" with ["copy", "gdrive:Board", "gdrive:Archive", "--include", "*.pdf", "--ignore-existing"]
    Then the program call succeeds
    And "rclone" ran with the option "--include"

  @E13-11
  Scenario: a rclone.conf next to the rclone program, which Kleia does not protect, stops every call
    Given the folder of the rclone program holds a file "rclone.conf"
    When the model runs "rclone.read" with ["lsjson", "gdrive:Board"]
    Then the program call ends with "invalid_args" and the code "rclone.config_beside_binary"
    And "rclone" ran only its probe

  @E13-11
  Scenario: a rclone.conf next to the rclone program found when Kleia starts is a protected zone
    Given the folder of the rclone program holds a file "rclone.conf"
    And Kleia found rclone when it started
    When the model runs "rclone.read" with ["lsjson", "gdrive:Board"]
    Then the program call succeeds

  @E13-11
  Scenario: a copy into the home folder is refused
    Given the user's home folder is the allowed folder
    When the model runs "rclone.write" with ["copy", "gdrive:Board", "<allowed>", "--ignore-existing"]
    Then the program call ends with "invalid_args" and the code "files.protected_zone"
    And "rclone" never ran
