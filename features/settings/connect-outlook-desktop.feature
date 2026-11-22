# language: en
@E10-12
Feature: Connecting a classic Outlook account from the settings
  On Windows where classic Outlook is installed, an account can be added
  from the settings, beside the other accounts, as one of the accounts of
  Outlook (ADR 0028 and 0029). The form explains beforehand that Outlook
  may warn that a program is trying to access it, and that Kleia needs the
  user to allow it; that warning only follows the user's click on "Connect
  to Outlook". Kleia then lists the accounts Outlook reports, with their
  addresses, and the user picks one.

  Save stores the StoreID of the account's delivery store, never its name,
  and its address: there is no secret, neither in config.yaml nor in the
  system keychain.

  The kind is offered only where classic Outlook is available: on Windows,
  with Outlook's COM automation installed. New Outlook and Outlook for Mac
  have none, and are never offered. Finding that out never asks Outlook
  anything. An account saved earlier is still listed where classic Outlook
  is no longer available.

  Classic Outlook is faked behind the automation bridge: no real Outlook
  runs, no COM object is created, no PowerShell is started.

  Background:
    Given the email module is switched on in the settings
    And classic Outlook is installed on this Windows computer and holds the accounts:
      | name     | store id                                 | address         |
      | Work     | 0000000038A1BB1005E5101AA1BB08002B2A56C2 | alice@corp.test |
      | Personal | 00000000F2C4D10A9B1D3A8E6F2C4D105D1C2B7E | alice@home.test |
    And the classic Outlook inbox of "alice@corp.test" holds the message "Password policy"

  Scenario: connecting to Outlook lists the accounts Outlook reports with their addresses, and writes nothing
    When the user connects, from the settings, the classic Outlook account "pc"
    Then the connection offers the Outlook accounts, in order:
      | address         | store id                                 |
      | alice@corp.test | 0000000038A1BB1005E5101AA1BB08002B2A56C2 |
      | alice@home.test | 00000000F2C4D10A9B1D3A8E6F2C4D105D1C2B7E |
    And classic Outlook was asked for its accounts only
    And the configuration file and the system keychain are as they were before

  Scenario: the Outlook account picked is saved by its StoreID and its address, with no secret
    Given the user connected, from the settings, the classic Outlook account "pc"
    When the user saves the classic Outlook account "pc" with the Outlook account of "alice@corp.test" picked
    Then the configuration file gives the classic Outlook account "pc" the store id "0000000038A1BB1005E5101AA1BB08002B2A56C2" and the address "alice@corp.test", and nothing else
    And the system keychain holds nothing under "module/email/accounts/pc/"
    And the inbox, opened without a restart, lists "Password policy" from the account "pc"

  Scenario: where classic Outlook is no longer available, the kind is not offered for a new account, and the account saved earlier is still listed
    Given the user connected and saved, from the settings, the classic Outlook account "pc" with the Outlook account of "alice@corp.test"
    And classic Outlook is no longer available on this computer
    When the user opens the settings of the email module
    Then the settings offer the kind "imap_smtp" for a new account, but not the kind "outlook_classic"
    And the settings list the account "pc" of kind "outlook_classic"
    And opening the settings asked classic Outlook nothing
