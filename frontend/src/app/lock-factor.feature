# language: en
@E21-7
Feature: Second factor of the local unlock
  Once a passphrase protects Kleia, the owner may add one second factor: an
  authenticator app (TOTP) or the platform authenticator of this machine.
  Enrolling an authenticator app shows its secret as text and as a QR code
  drawn by Kleia itself, asks for a current code, then shows the ten
  recovery codes once. With a factor enrolled, the unlock form asks for the
  passphrase and the factor in one attempt; a recovery code can stand in for
  the factor. The platform prompt is only offered when this machine has a
  platform authenticator.

  Background:
    Given the authenticator app currently shows the code "492039"

  Scenario: starting a TOTP enrollment shows the secret as text and as a QR code
    Given Kleia is unlocked behind the passphrase "correct horse" and I have opened the Lock section of the settings
    When I set up an authenticator app with the passphrase "correct horse"
    Then the secret "JBSWY3DPEHPK3PXP" is shown as text
    And a QR code of the setup is shown
    And no request has left Kleia
    And Kleia is still protected by the passphrase alone

  Scenario: confirming the TOTP enrollment reveals the ten recovery codes
    Given Kleia is unlocked behind the passphrase "correct horse" and I have started setting up an authenticator app
    When I confirm the setup with the code "492039"
    Then the authenticator app protects Kleia
    And the ten recovery codes are shown

  Scenario: the recovery codes are not shown again once saved
    Given Kleia is unlocked behind the passphrase "correct horse" and the ten recovery codes of a new authenticator app are shown
    When I confirm that I have saved the recovery codes
    Then no recovery code is shown
    And the Lock section offers to remove the second factor

  Scenario: unlocking with the passphrase and a code from the authenticator app
    Given Kleia is locked behind the passphrase "correct horse" and the authenticator app
    When I unlock with the passphrase "correct horse" and the code "492039"
    Then Kleia is unlocked
    And the shell is shown

  Scenario: unlocking with a recovery code instead of the authenticator app
    Given Kleia is locked behind the passphrase "correct horse" and the authenticator app
    When I unlock with the passphrase "correct horse" and the recovery code "7K2QD-M9XPA"
    Then Kleia is unlocked
    And the shell is shown

  Scenario: the platform prompt is hidden when this machine has no platform authenticator
    Given Kleia is locked behind the passphrase "correct horse" and the platform authenticator
    And this machine reports no platform authenticator
    When Kleia starts
    Then the unlock form asks for the passphrase
    And no Touch ID or Windows Hello action is offered
    And the unlock form offers to "Use a recovery code"
