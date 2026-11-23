# language: en
@E21-2
Feature: Passphrase lock
  The owner chooses once: leave this Kleia unlocked, or set a passphrase. The
  decline is remembered in the settings file; the passphrase is kept only as
  an Argon2id verifier in the system keychain, under "lock/passphrase". A
  verifier in the keychain locks Kleia at launch whatever the settings file
  says, and a passphrase is never read from the environment.

  A wrong passphrase delays the next attempt: 1 s, then doubling, capped at
  60 s, counted from the last failure. The delay is kept in the keychain, so a
  restart does not reset it; the right passphrase resets it. Nothing is ever
  deleted after a failure.

  Kleia is played with the lock of the domain over a keychain double, the
  settings file in a temporary folder, and a clock fixed by the scenario: a
  restart is a new lock over the same keychain and the same settings file.

  Scenario: the one-time decline survives a restart
    Given the owner has declined the lock
    When Kleia is relaunched
    Then Kleia is open
    And the settings file remembers the decline

  Scenario: setting a passphrase locks Kleia
    Given Kleia starts for the first time
    When the owner sets the passphrase "correct horse battery"
    Then Kleia accepts it
    And Kleia is locked
    And the keychain holds under "lock/passphrase" an Argon2id verifier, never the passphrase itself

  Scenario: a passphrase can be set after declining the lock
    Given the owner has declined the lock
    When the owner sets the passphrase "correct horse battery"
    Then Kleia accepts it
    And Kleia is locked

  Scenario Outline: a deleted or edited settings file does not unlock
    Given the owner has set the passphrase "correct horse battery"
    And the settings file <settings>
    When Kleia is relaunched
    Then Kleia is locked

    Examples:
      | settings            |
      | is left as it was   |
      | has been deleted    |
      | remembers a decline |

  Scenario: a passphrase in the environment is ignored
    Given a simulated, empty system keychain
    And the environment variable "KLEIA_SECRET_LOCK_PASSPHRASE" holds the verifier of "correct horse battery"
    When Kleia starts on the system keychain
    Then Kleia is undecided

  Scenario: a keychain that fails at launch leaves Kleia locked
    Given the owner has set the passphrase "correct horse battery"
    And the system keychain stops answering
    And Kleia has been relaunched
    When the owner unlocks with "correct horse battery"
    Then Kleia refuses it with the code "settings.keychain_unavailable"
    And Kleia is locked

  Scenario: disabling the lock removes the verifier
    Given the owner has set the passphrase "correct horse battery" and unlocked Kleia
    When the owner disables the lock with "correct horse battery"
    Then Kleia accepts it
    And Kleia is open
    And the keychain holds nothing under "lock/passphrase"
    And the settings file remembers the decline

  Scenario Outline: a refused request changes nothing
    Given the owner has <history>
    When the owner <action>
    Then Kleia refuses it with the code "<code>"
    And Kleia is <decision>
    And the keychain still holds what it held under "lock/passphrase"

    Examples:
      | history                                                       | action                                       | code                      | decision |
      | declined the lock                                             | sets the passphrase "short"                  | lock.passphrase_too_short | open     |
      | set the passphrase "correct horse battery"                    | unlocks with "wrong horse battery"           | lock.passphrase_wrong     | locked   |
      | set the passphrase "correct horse battery" and unlocked Kleia | declines the lock                            | lock.already_enabled      | unlocked |
      | set the passphrase "correct horse battery" and unlocked Kleia | disables the lock with "wrong horse battery" | lock.passphrase_wrong     | unlocked |

  Scenario Outline: the wrong passphrase backs off
    Given the owner has set the passphrase "correct horse battery"
    And the owner has typed a wrong passphrase <failures> times, each once the delay was over
    When the owner unlocks with "correct horse battery" <after> after the last failure
    Then Kleia refuses it with the code "lock.backoff" and the parameter "wait_ms" = "<wait_ms>"
    And Kleia is locked

    Examples:
      | failures | after | wait_ms |
      | 1        | 0s    | 1000    |
      | 1        | 400ms | 600     |
      | 2        | 0s    | 2000    |
      | 3        | 1.5s  | 2500    |
      | 7        | 0s    | 60000   |

  Scenario: the right passphrase after the delay unlocks and resets the delay
    Given the owner has set the passphrase "correct horse battery"
    And the owner has typed a wrong passphrase 3 times, each once the delay was over
    And the owner has unlocked Kleia with "correct horse battery" 4s after the last failure
    And the owner has locked Kleia
    And the owner has typed a wrong passphrase 1 time, each once the delay was over
    When the owner unlocks with "correct horse battery" 1s after the last failure
    Then Kleia accepts it
    And Kleia is unlocked

  Scenario: the backoff survives a restart
    Given the owner has set the passphrase "correct horse battery"
    And the owner has typed a wrong passphrase 2 times, each once the delay was over
    And Kleia has been relaunched
    When the owner unlocks with "correct horse battery" 0s after the last failure
    Then Kleia refuses it with the code "lock.backoff" and the parameter "wait_ms" = "2000"
    And Kleia is locked
