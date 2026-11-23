# language: en
@E21-4
Feature: Platform authenticator as the second factor
  Instead of an authenticator app, the owner may use the authenticator of
  this machine: Touch ID on macOS, Windows Hello on Windows. Linux, and a Mac
  without Touch ID set up, offer none. Kleia asks the operating system for it
  every time, and never stores it.

  Enrolling is two steps, made while unlocked: begin with the passphrase (and
  the current factor, when one is enrolled), then confirm at one prompt of the
  operating system. Only the confirmation replaces the previous factor, and it
  shows ten recovery codes, once. The keychain record under "lock/factor"
  holds the method, the Touch ID finger set the prompt was answered with, and
  the SHA-256 hashes of the unused recovery codes: no secret and no biometric
  template.

  With the factor enrolled, unlocking takes the passphrase, then a confirmed
  prompt or one of the recovery codes, each valid once. A cancelled prompt
  delays the next attempt exactly as a wrong passphrase does. When the
  machine no longer offers the authenticator, or Touch ID's fingers changed,
  the prompt is not shown, nothing is delayed, and only a recovery code
  unlocks.

  Kleia is played with the lock of the domain over a keychain double and a
  clock fixed by the scenario; the operating system's authenticator is a
  scripted double that never prompts anyone and records the reason of every
  prompt.

  Scenario: a machine without a platform authenticator refuses to enroll it
    Given this machine offers no platform authenticator
    And the owner has set the passphrase "correct horse battery" and unlocked Kleia
    When the owner begins enrolling the platform authenticator with "correct horse battery" and no second factor
    Then Kleia refuses it with the code "lock.factor_unavailable" for the method "platform" on the operating system Kleia runs on
    And Kleia reports the platform authenticator "none"
    And the operating system showed no prompt
    And the second factor is "none"
    And the keychain holds nothing under "lock/factor"

  Scenario: enrolling the platform authenticator replaces an authenticator app
    Given this machine offers Touch ID with the fingers "finger-set-1" enrolled
    And the owner, whose passphrase is "correct horse battery", has enrolled an authenticator app
    And the owner has begun enrolling the platform authenticator 1m later with "correct horse battery" and the code the authenticator app shows
    When the owner confirms the platform enrollment at the prompt "Use Touch ID to enroll it in Kleia"
    Then Kleia accepts it
    And the operating system showed one prompt, with the reason "Use Touch ID to enroll it in Kleia"
    And Kleia shows ten different recovery codes written XXXXX-XXXXX in Crockford base32
    And the second factor is "platform"
    And Kleia reports the platform authenticator "touch_id"
    And the keychain holds under "lock/factor" the platform factor bound to the fingers "finger-set-1" and the SHA-256 hashes of 10 unused recovery codes, with no secret

  Scenario: a confirmed prompt unlocks once the passphrase is right
    Given this machine offers Touch ID with the fingers "finger-set-1" enrolled
    And the owner, whose passphrase is "correct horse battery", has enrolled the platform authenticator
    And the owner has locked Kleia
    When the owner unlocks 1m later with "correct horse battery" and a confirmed platform prompt
    Then Kleia accepts it
    And Kleia is unlocked
    And the operating system showed one prompt, with the reason "Unlock Kleia"

  Scenario: a cancelled prompt keeps Kleia locked and delays the next attempt
    Given this machine offers Touch ID with the fingers "finger-set-1" enrolled
    And the owner, whose passphrase is "correct horse battery", has enrolled the platform authenticator
    And the owner has locked Kleia
    When the owner unlocks 1m later with "correct horse battery" and a cancelled platform prompt
    Then Kleia refuses it with the code "lock.factor_wrong"
    And Kleia is locked
    And the next attempt is delayed by 1s

  Scenario Outline: an authenticator no longer available is not prompted and delays nothing
    Given this machine offers Touch ID with the fingers "finger-set-1" enrolled
    And the owner, whose passphrase is "correct horse battery", has enrolled the platform authenticator
    And the owner has locked Kleia
    And <change>
    When the owner unlocks 1m later with "correct horse battery" and a confirmed platform prompt
    Then Kleia refuses it with the code "lock.factor_unavailable" for the method "platform" on the operating system Kleia runs on
    And Kleia is locked
    And the operating system showed no prompt
    And the keychain still holds what it held under "lock/attempts"
    And the second factor is "platform"

    Examples:
      | change                                                          |
      | this machine no longer offers a platform authenticator          |
      | the fingers enrolled in Touch ID have changed to "finger-set-2" |

  Scenario: a recovery code unlocks once when the authenticator is gone, then is refused
    Given this machine offers Touch ID with the fingers "finger-set-1" enrolled
    And the owner, whose passphrase is "correct horse battery", has enrolled the platform authenticator
    And the owner has locked Kleia
    And this machine no longer offers a platform authenticator
    And the owner has unlocked Kleia 1m later with "correct horse battery" and the first recovery code
    And the owner has locked Kleia
    When the owner unlocks 1m later with "correct horse battery" and the first recovery code
    Then Kleia refuses it with the code "lock.factor_wrong"
    And Kleia is locked
    And the second factor is "platform"
    And the keychain holds under "lock/factor" the platform factor bound to the fingers "finger-set-1" and the SHA-256 hashes of 9 unused recovery codes, with no secret

  Scenario: enrolling the platform authenticator again requires the current factor
    Given this machine offers Touch ID with the fingers "finger-set-1" enrolled
    And the owner, whose passphrase is "correct horse battery", has enrolled the platform authenticator
    When the owner begins enrolling the platform authenticator 1m later with "correct horse battery" and no second factor
    Then Kleia refuses it with the code "lock.factor_wrong"
    And the next attempt is delayed by 1s
    And Kleia is unlocked
    And the keychain still holds what it held under "lock/factor"
