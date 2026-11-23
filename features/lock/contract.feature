# language: en
@E21-1
Feature: Local unlock contract
  The lock is one local owner's choice, made once: decline it (open) or set a
  passphrase (locked). A locked app opens with the passphrase, and the second
  factor when one is enrolled (unlocked); it locks again on demand. Every
  credential change happens while unlocked.

  Each action is allowed from some decisions only. An action outside that
  table is refused with a stable code and leaves the decision as it was:
  "lock.not_enabled" while no passphrase is set, "lock.locked" while locked,
  "lock.already_enabled" when the lock is declined or set up again while
  unlocked, "lock.not_enrolled" when nothing is enrolled or pending.

  These scenarios hold the contract on the scripted fake of the port, the
  double every later ticket of the epic builds on.

  Scenario: a locked lock refuses a passphrase change with lock.locked
    Given the lock is locked
    When the user changes the passphrase
    Then the lock refuses it with the code "lock.locked"
    And the lock is still locked

  Scenario Outline: an action outside the table is refused and leaves the decision as it was
    Given the lock is <decision>
    When the user <action>
    Then the lock refuses it with the code "<code>"
    And the lock is still <decision>

    Examples: while locked, only unlocking and locking are allowed
      | decision | action                            | code         |
      | locked   | declines the lock                 | lock.locked  |
      | locked   | sets a passphrase                 | lock.locked  |
      | locked   | disables the lock                 | lock.locked  |
      | locked   | begins a TOTP enrollment          | lock.locked  |
      | locked   | confirms the TOTP enrollment      | lock.locked  |
      | locked   | begins a platform enrollment      | lock.locked  |
      | locked   | confirms the platform enrollment  | lock.locked  |
      | locked   | clears the second factor          | lock.locked  |

    Examples: before the choice, only declining and setting a passphrase are allowed
      | decision  | action                            | code             |
      | undecided | unlocks                           | lock.not_enabled |
      | undecided | locks now                         | lock.not_enabled |
      | undecided | changes the passphrase            | lock.not_enabled |
      | undecided | disables the lock                 | lock.not_enabled |
      | undecided | begins a TOTP enrollment          | lock.not_enabled |
      | undecided | confirms the TOTP enrollment      | lock.not_enabled |
      | undecided | begins a platform enrollment      | lock.not_enabled |
      | undecided | confirms the platform enrollment  | lock.not_enabled |
      | undecided | clears the second factor          | lock.not_enabled |

    Examples: once declined, only declining again and setting a passphrase are allowed
      | decision | action                            | code             |
      | open     | unlocks                           | lock.not_enabled |
      | open     | locks now                         | lock.not_enabled |
      | open     | changes the passphrase            | lock.not_enabled |
      | open     | disables the lock                 | lock.not_enabled |
      | open     | begins a TOTP enrollment          | lock.not_enabled |
      | open     | confirms the TOTP enrollment      | lock.not_enabled |
      | open     | begins a platform enrollment      | lock.not_enabled |
      | open     | confirms the platform enrollment  | lock.not_enabled |
      | open     | clears the second factor          | lock.not_enabled |

    Examples: while unlocked, the lock cannot be chosen again
      | decision | action            | code                 |
      | unlocked | declines the lock | lock.already_enabled |
      | unlocked | sets a passphrase | lock.already_enabled |

  Scenario Outline: an action in the table moves the lock to its next decision
    Given the lock is <decision>
    When the user <action>
    Then the lock accepts it
    And the lock is now <next>

    Examples:
      | decision  | action                   | next     |
      | undecided | declines the lock        | open     |
      | open      | declines the lock        | open     |
      | undecided | sets a passphrase        | locked   |
      | open      | sets a passphrase        | locked   |
      | locked    | unlocks                  | unlocked |
      | locked    | locks now                | locked   |
      | unlocked  | locks now                | locked   |
      | unlocked  | unlocks                  | unlocked |
      | unlocked  | changes the passphrase   | unlocked |
      | unlocked  | begins a TOTP enrollment | unlocked |
      | unlocked  | disables the lock        | open     |

  Scenario: clearing a second factor that was never enrolled is refused
    Given the lock is unlocked
    When the user clears the second factor
    Then the lock refuses it with the code "lock.not_enrolled"
    And the lock is still unlocked

  Scenario: locking drops a pending TOTP enrollment
    Given the lock is unlocked
    And the user has begun a TOTP enrollment
    And the user has locked and unlocked the app again
    When the user confirms the TOTP enrollment
    Then the lock refuses it with the code "lock.not_enrolled" and the parameter "method" = "totp"
    And the lock is still unlocked

  Scenario: every lock code is in the catalogue with an English and a French string
    Then the catalogue holds these codes, each with an "en" and a "fr" string:
      | code                      |
      | lock.passphrase_too_short |
      | lock.passphrase_wrong     |
      | lock.factor_wrong         |
      | lock.factor_unavailable   |
      | lock.locked               |
      | lock.not_enrolled         |
      | lock.backoff              |
      | lock.not_enabled          |
      | lock.already_enabled      |
