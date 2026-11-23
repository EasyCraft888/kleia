# language: en
@E21-3
Feature: TOTP second factor and recovery codes
  Once a passphrase is set, the owner may add an authenticator app as the
  single second factor. Enrolling is two steps, made while unlocked: begin
  with the passphrase (and the current factor, when one is enrolled), which
  gives the app a new secret and its otpauth URI; then confirm with the first
  code the app shows. Only the confirmation replaces the previous factor, and
  it shows ten recovery codes, once.

  With the factor enrolled, unlocking takes the passphrase, then a code of the
  app (30 s steps, one step of clock skew either way, a code never accepted
  twice) or one of the recovery codes, each valid once. A wrong factor delays
  the next attempt exactly as a wrong passphrase does.

  The keychain holds the factor in one record, under "lock/factor": its
  method, its secret, and the SHA-256 hashes of the unused recovery codes,
  never the codes themselves.

  Kleia is played with the lock of the domain over a keychain double and a
  clock fixed by the scenario; the authenticator app is played by computing
  RFC 6238 codes from the secret Kleia gave it.

  Scenario: enrolling an authenticator app shows ten recovery codes, once
    Given the owner has set the passphrase "correct horse battery" and unlocked Kleia
    And the owner has begun enrolling an authenticator app with "correct horse battery" and no second factor
    When the owner confirms the enrollment with the code the authenticator app shows
    Then Kleia accepts it
    And the authenticator app received a 20-byte secret in unpadded base32 and the URI "otpauth://totp/Kleia?secret=<secret>&issuer=Kleia&algorithm=SHA1&digits=6&period=30"
    And Kleia shows ten different recovery codes written XXXXX-XXXXX in Crockford base32
    And the second factor is "totp"
    And the keychain held nothing under "lock/factor" before the confirmation
    And the keychain holds under "lock/factor" the secret of the authenticator app and the SHA-256 hashes of 10 unused recovery codes, never the codes themselves

  Scenario: a code accepted at enrollment unlocks once the passphrase is right
    Given the owner, whose passphrase is "correct horse battery", has enrolled an authenticator app
    And the owner has locked Kleia
    When the owner unlocks 1m later with "correct horse battery" and the code the authenticator app shows
    Then Kleia accepts it
    And Kleia is unlocked

  Scenario Outline: a rejected second factor keeps Kleia locked and delays the next attempt
    Given the owner, whose passphrase is "correct horse battery", has enrolled an authenticator app
    And the owner has locked Kleia
    When the owner unlocks 1m later with <passphrase> and <factor>
    Then Kleia refuses it with the code "<code>"
    And Kleia is locked
    And the next attempt is delayed by 1s

    Examples:
      | passphrase              | factor                               | code                  |
      | "correct horse battery" | a wrong authenticator code           | lock.factor_wrong     |
      | "correct horse battery" | no second factor                     | lock.factor_wrong     |
      | no passphrase           | the code the authenticator app shows | lock.passphrase_wrong |

  Scenario: an authenticator code is not accepted twice
    Given the owner, whose passphrase is "correct horse battery", has enrolled an authenticator app
    And the owner has locked Kleia
    When the owner unlocks 10s later with "correct horse battery" and the authenticator code used last
    Then Kleia refuses it with the code "lock.factor_wrong"
    And Kleia is locked

  Scenario: a recovery code unlocks once, then is refused
    Given the owner, whose passphrase is "correct horse battery", has enrolled an authenticator app
    And the owner has locked Kleia
    And the owner has unlocked Kleia 1m later with "correct horse battery" and the first recovery code typed in lowercase with a space for the dash
    And the owner has locked Kleia
    When the owner unlocks 1m later with "correct horse battery" and the first recovery code
    Then Kleia refuses it with the code "lock.factor_wrong"
    And Kleia is locked
    And the second factor is "totp"
    And the keychain holds under "lock/factor" the secret of the authenticator app and the SHA-256 hashes of 9 unused recovery codes, never the codes themselves

  Scenario: an abandoned enrollment keeps the previous factor
    Given the owner, whose passphrase is "correct horse battery", has enrolled an authenticator app
    And the owner has begun enrolling a new authenticator app 1m later with "correct horse battery" and the code the authenticator app shows
    And the owner has locked Kleia
    And the owner has unlocked Kleia 1m later with "correct horse battery" and the code the authenticator app shows
    When the owner confirms the enrollment with the code the new authenticator app shows
    Then Kleia refuses it with the code "lock.not_enrolled" and the parameter "method" = "totp"
    And the second factor is "totp"
    And the keychain holds under "lock/factor" the secret of the authenticator app and the SHA-256 hashes of 10 unused recovery codes, never the codes themselves

  Scenario: enrolling a new authenticator app requires the current factor
    Given the owner, whose passphrase is "correct horse battery", has enrolled an authenticator app
    When the owner begins enrolling a new authenticator app 1m later with "correct horse battery" and no second factor
    Then Kleia refuses it with the code "lock.factor_wrong"
    And the next attempt is delayed by 1s
    And Kleia is unlocked
    And the keychain still holds what it held under "lock/factor"

  Scenario: switching the factor off keeps the passphrase
    Given the owner, whose passphrase is "correct horse battery", has enrolled an authenticator app
    When the owner switches the second factor off 1m later with "correct horse battery" and the code the authenticator app shows
    Then Kleia accepts it
    And the second factor is "none"
    And Kleia is unlocked
    And the keychain holds nothing under "lock/factor"
    And the keychain still holds what it held under "lock/passphrase"
