# language: en
@E10-9
Feature: Connecting an Apple Mail account from the settings
  On a Mac where Apple Mail is installed, an account can be added from the
  settings, beside the other accounts, as one of the accounts of Apple Mail
  (ADR 0028 and 0029). The form says beforehand that Mail will open and
  that macOS will ask whether Kleia may control it; the permission prompt
  only follows the user's click on "Connect to Mail". Kleia then lists the
  accounts of Apple Mail with their addresses, and the user picks one.

  Save stores the stable id Apple Mail gives the account, never its name,
  and its address: there is no secret, neither in config.yaml nor in the
  system keychain. When macOS refuses Kleia the control of Mail, the
  connection is refused with its own code, and nothing is written.

  The kind is offered only where Apple Mail is available. Finding that out
  never asks the app anything. An account saved earlier is still listed
  where Apple Mail is no longer available.

  Apple Mail is faked behind the automation bridge: no real mail app runs,
  no Apple event is sent.

  Background:
    Given the email module is switched on in the settings
    And Apple Mail is installed on this Mac and holds the accounts:
      | name   | id                                   | address           |
      | iCloud | 5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10 | alice@icloud.test |
      | Home   | 9A4F6E21-7C3B-4D58-A0E2-6B9C1D3F5E87 | alice@home.test   |
    And the Apple Mail inbox of "alice@icloud.test" holds the message "Welcome to iCloud"

  Scenario: connecting to Mail lists the accounts of Apple Mail with their addresses, and writes nothing
    When the user connects, from the settings, the Apple Mail account "mac"
    Then the connection offers the Mail accounts, in order:
      | address           | id                                   |
      | alice@icloud.test | 5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10 |
      | alice@home.test   | 9A4F6E21-7C3B-4D58-A0E2-6B9C1D3F5E87 |
    And Apple Mail was asked for its accounts only
    And the configuration file and the system keychain are as they were before

  Scenario: the Mail account picked is saved by its id and its address, with no secret, beside an IMAP one
    Given a mail server on loopback TLS, for IMAP and SMTP, with the users:
      | username        | password    |
      | alice@work.test | work-pass-2 |
    And the inbox of "alice@work.test" holds the message "Budget 2027"
    And the user added from the settings the account "work" for "alice@work.test" with the password "work-pass-2"
    And the user connected, from the settings, the Apple Mail account "mac"
    When the user saves the Apple Mail account "mac" with the Mail account of "alice@icloud.test" picked
    Then the configuration file gives the Apple Mail account "mac" the id "5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10" and the address "alice@icloud.test", and nothing else
    And the system keychain holds nothing under "module/email/accounts/mac/"
    And the inbox, opened without a restart, lists "Welcome to iCloud" from the account "mac"
    And the inbox, opened again, lists "Budget 2027" from the account "work"

  Scenario: when macOS refuses Kleia the control of Mail, the connection is refused with its own code and nothing is written
    Given macOS refuses Kleia the control of Apple Mail
    When the user connects, from the settings, the Apple Mail account "mac"
    Then the sign-in is refused with the code "email.automation_denied"
    And the configuration file and the system keychain are as they were before

  Scenario: where Apple Mail is no longer available, the kind is not offered for a new account, and the account saved earlier is still listed
    Given the user connected and saved, from the settings, the Apple Mail account "mac" with the Mail account of "alice@icloud.test"
    And Apple Mail is no longer available on this computer
    When the user opens the settings of the email module
    Then the settings offer the kind "imap_smtp" for a new account, but not the kind "apple_mail"
    And the settings list the account "mac" of kind "apple_mail"
    And opening the settings asked Apple Mail nothing
