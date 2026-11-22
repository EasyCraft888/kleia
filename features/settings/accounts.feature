# language: en
@E10-6
Feature: Email accounts in the settings
  The user adds, edits and removes several email accounts from the settings
  (ADR 0019 "Module accounts"). The name typed when adding an account is its
  id and never changes. Passwords live in the system keychain only, never in
  config.yaml. Every change reaches the inbox and the email tools at once,
  without a restart. An account removed then added again under the same name
  is a new account: references to the old one's messages no longer open.

  A connection test checks the account as typed, before it is saved, on the
  reading side (IMAP) and on the sending side (SMTP). It stores nothing and
  never sends an email.

  Background:
    Given the email module is switched on in the settings
    And a mail server on loopback TLS, for IMAP and SMTP, with the users:
      | username        | password    |
      | alice@home.test | home-pass-1 |
      | alice@work.test | work-pass-2 |
    And the inbox of "alice@work.test" holds the message "Budget 2027"

  Scenario: two accounts are added from the settings and only their names reach config.yaml
    When the user adds from the settings the accounts:
      | name | username        | password    |
      | home | alice@home.test | home-pass-1 |
      | work | alice@work.test | work-pass-2 |
    Then the configuration file lists the email accounts "home" and "work" of kind "imap_smtp"
    And the configuration file holds neither "home-pass-1" nor "work-pass-2"
    And the system keychain holds "home-pass-1" under "module/email/accounts/home/password"
    And the system keychain holds "work-pass-2" under "module/email/accounts/work/password"
    And the inbox, opened without a restart, lists "Budget 2027" from the account "work"

  Scenario: an account edited with an empty password keeps its stored password and its references
    Given the user added from the settings the account "work" for "alice@work.test" with the password "work-pass-2"
    And the user opened the inbox
    When the user edits the account "work" from the settings, setting its address to "alice.martin@work.test" and leaving the password empty
    Then the configuration file gives the email account "work" the address "alice.martin@work.test" and the kind "imap_smtp"
    And the system keychain holds "work-pass-2" under "module/email/accounts/work/password"
    And "Budget 2027" still opens from the earlier listing

  Scenario Outline: an account name that is not a valid, free id is refused and nothing is written
    Given the user added from the settings the account "home" for "alice@home.test" with the password "home-pass-1"
    When the user adds from the settings the account "<name>" for "alice@work.test" with the password "work-pass-2"
    Then the settings refuse the account with the code "<code>" naming the id "<name>"
    And the configuration file and the system keychain are as they were before

    Examples:
      | name                              | code                         |
      | Work                              | settings.account_id_invalid  |
      | a_name_of_thirty_three_characters | settings.account_id_too_long |
      | home                              | settings.account_exists      |

  Scenario: when the keychain cannot store the password, the account is not added
    Given the system keychain refuses to store secrets
    When the user adds from the settings the account "work" for "alice@work.test" with the password "work-pass-2"
    Then the settings refuse the account with the code "settings.keychain_unavailable"
    And the configuration file and the system keychain are as they were before

  Scenario: removing an account deletes its password and the inbox and the tools no longer know it
    Given the user added from the settings the account "home" for "alice@home.test" with the password "home-pass-1"
    And the user added from the settings the account "work" for "alice@work.test" with the password "work-pass-2"
    And the user opened the inbox
    When the user removes the account "work" from the settings
    Then the configuration file lists the email account "home" only
    And the system keychain holds nothing under "module/email/accounts/work/"
    And the system keychain holds "home-pass-1" under "module/email/accounts/home/password"
    And opening "Budget 2027" from the earlier listing is refused with "email.unknown_account" naming the account "work"
    And the tool "email.read", given the earlier reference of "Budget 2027", fails with "email.unknown_account"

  Scenario: when the keychain cannot delete the password, the account is kept
    Given the user added from the settings the account "work" for "alice@work.test" with the password "work-pass-2"
    And the system keychain refuses to delete secrets
    When the user removes the account "work" from the settings
    Then the settings refuse the account with the code "settings.keychain_unavailable"
    And the configuration file and the system keychain are as they were before

  Scenario: an account removed then added again under the same name does not answer to its old references
    Given the user added from the settings the account "work" for "alice@work.test" with the password "work-pass-2"
    And the user opened the inbox
    And the user removed the account "work" from the settings
    When the user adds from the settings the account "work" for "alice@work.test" with the password "work-pass-2"
    Then opening "Budget 2027" from the earlier listing is refused with "email.unknown_account" naming the account "work"
    And the tool "email.read", given the earlier reference of "Budget 2027", fails with "email.unknown_account"
    And the inbox, opened again, lists "Budget 2027" from the account "work" under a new reference

  Scenario: the connection test checks the typed account on both sides, stores nothing and sends nothing
    When the user tests, before saving, the account "perso" for "alice@home.test" with the password "home-pass-1"
    Then the test reports the side "read" as succeeded
    And the test reports the side "send" as succeeded
    And the SMTP server authenticated "alice@home.test" and received no MAIL FROM
    And the system keychain holds nothing under "module/email/accounts/perso/"
    And the configuration file has no email account "perso"

  Scenario: a wrong password fails the connection test on each side with its code
    When the user tests, before saving, the account "perso" for "alice@home.test" with the password "not-the-password"
    Then the test reports the side "read" as failed with "email.auth_failed" naming the account "perso"
    And the test reports the side "send" as failed with "email.auth_failed" naming the account "perso"
