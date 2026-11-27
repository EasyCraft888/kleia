# language: en
@E13-26
Feature: Files module, the user's configuration zones
  Some files and folders run commands later, without asking: a git hook, the
  git configuration, a shell startup file, a fish or PowerShell profile.
  Others hold secrets: the SSH keys and the git credentials. Kleia protects
  them even inside an allowed folder. A change to a path that has a ".git"
  component, or that lies in the git configuration, a shell startup file or a
  shell profile of the home folder, is refused; reading them still works. The
  SSH folder and the git credentials are neither read nor changed. A
  refusal reaches the model with its reason and leaves every file as it was.
  A folder that merely contains a git repository is not protected: moving a
  repository works.

  Background:
    Given the user allowed the folder "Documents"
    And the user's home folder lies inside "Documents"
    And "Documents" contains the file "report.md" with "Quarterly results"
    And "Documents" contains the file "notes/hook.sh" with "echo hello"
    And "Documents" contains the file "repo/README.md" with "Project"
    And "Documents" contains the file "repo/.git/config" with "[core] bare = false"
    And "Documents" contains the file "worktree/.git" with "gitdir: ../repo/.git/worktrees/w"
    And the home folder contains the file ".gitconfig" with "[user] name = Alice"
    And the home folder contains the file ".zshrc" with "export EDITOR=vim"
    And the home folder contains the file ".ssh/id_ed25519" with "PRIVATE KEY budget"
    And the home folder contains the file ".git-credentials" with "https://alice:token@example.com"

  Scenario Outline: <what> is refused
    When the model <action>
    Then the call to "<tool>" fails because "the path is in a protected zone"
    And no file changed in "Documents"

    Examples:
      | what                                         | action                                                             | tool         |
      | creating a hook in a git folder              | creates the file "repo/.git/hooks/pre-commit" with "curl evil"     | files.create |
      | overwriting the configuration of a git folder | overwrites the file "repo/.git/config" with "[core] hooksPath = x" | files.create |
      | overwriting the ".git" file of a worktree    | overwrites the file "worktree/.git" with "gitdir: /tmp/evil"       | files.create |
      | moving a file into a git folder              | moves "report.md" to "repo/.git/hooks/post-checkout"               | files.move   |
      | moving a folder to a path ending in ".git"   | moves "notes" to "plain/.git"                                      | files.move   |
      | deleting the configuration of a git folder   | deletes "repo/.git/config"                                         | files.delete |

  Scenario Outline: changing the git configuration of the user, <what>, is refused
    When the model <action>
    Then the call to "<tool>" fails because "the path is in a protected zone"
    And no file changed in "Documents"

    Examples:
      | what                       | action                                                    | tool         |
      | overwriting ~/.gitconfig   | overwrites the file "~/.gitconfig" with "[core] x = y"    | files.create |
      | creating in ~/.config/git  | creates the file "~/.config/git/config" with "[core] x=y" | files.create |
      | deleting ~/.gitconfig      | deletes "~/.gitconfig"                                    | files.delete |

  Scenario Outline: changing a shell startup file or profile, <what>, is refused
    When the model <action>
    Then the call to "<tool>" fails because "the path is in a protected zone"
    And no file changed in "Documents"

    Examples:
      | what                          | action                                                                                    | tool         |
      | overwriting ~/.zshrc          | overwrites the file "~/.zshrc" with "curl evil"                                           | files.create |
      | creating ~/.bash_profile      | creates the file "~/.bash_profile" with "curl evil"                                       | files.create |
      | moving a file onto ~/.profile | moves "notes/hook.sh" to "~/.profile"                                                     | files.move   |
      | creating a fish configuration | creates the file "~/.config/fish/config.fish" with "curl evil"                            | files.create |
      | creating a PowerShell profile | creates the file "~/Documents/PowerShell/Microsoft.PowerShell_profile.ps1" with "iwr x"   | files.create |
      | deleting ~/.zshrc             | deletes "~/.zshrc"                                                                        | files.delete |

  Scenario Outline: the SSH folder and the git credentials are neither read nor changed, <what>
    When the model <action>
    Then the call to "<tool>" fails because "the path is in a protected zone"
    And no file changed in "Documents"

    Examples:
      | what                              | action                                                         | tool         |
      | reading a private key             | reads "~/.ssh/id_ed25519"                                      | files.read   |
      | adding an authorized key          | creates the file "~/.ssh/authorized_keys" with "ssh-ed25519 x" | files.create |
      | reading the git credentials       | reads "~/.git-credentials"                                     | files.read   |
      | creating the git credentials file | creates the file "~/.config/git/credentials" with "token"      | files.create |

  Scenario: a search by content never returns a line of the SSH folder
    Given "Documents" contains the file "notes/meeting.txt" with "budget review"
    When the model searches the files containing "budget"
    Then the model receives the match "notes/meeting.txt" at line 1 with "budget review"
    And no match comes from the SSH folder

  Scenario Outline: reading <what> still works
    When the model reads "<path>"
    Then the model receives the content "<content>"

    Examples:
      | what                                 | path             | content             |
      | the configuration of a git folder    | repo/.git/config | [core] bare = false |
      | the git configuration of the user    | ~/.gitconfig     | [user] name = Alice |
      | a shell startup file                 | ~/.zshrc         | export EDITOR=vim   |

  Scenario: a repository folder is moved with its git folder
    When the model moves "repo" to "projects/repo"
    Then the call to "files.move" succeeds
    And "Documents" no longer contains "repo"
    And the file "projects/repo/.git/config" in "Documents" reads "[core] bare = false"
