# language: en
@E28-2
Feature: Settings › Contacts
  On the page of the contacts module (Settings › Contacts), the user sees
  the connected Gmail and Outlook accounts, each with a switch for its
  contacts, off by default. Turning one on signs in again in the browser,
  asking the contacts only; turning it off deletes the contacts account.
  The email account is never changed. A refusal shows its own message.

  Scenario: the connected accounts are listed, their contacts off by default
    Given Kleia has the connected accounts
      | account | address            | kind      | on  |
      | perso   | alice@gmail.test   | google    | off |
      | work    | alice@contoso.test | microsoft | off |
    When the user opens Settings › Contacts
    Then the switch "Contacts of alice@gmail.test" is off
    And the switch "Contacts of alice@contoso.test" is off
    And the row "Contacts of alice@contoso.test" says "Outlook contacts"

  Scenario: turning the contacts on asks Kleia to sign them in, then shows them on
    Given Kleia has the connected accounts
      | account | address          | kind   | on  |
      | perso   | alice@gmail.test | google | off |
    And the user opened Settings › Contacts
    When the user turns on the switch "Contacts of alice@gmail.test"
    Then Kleia was asked to turn on the contacts of "perso"
    And the switch "Contacts of alice@gmail.test" is on

  Scenario: turning the contacts off asks Kleia to delete them, then shows them off
    Given Kleia has the connected accounts
      | account | address          | kind   | on |
      | perso   | alice@gmail.test | google | on |
    And the user opened Settings › Contacts
    When the user turns off the switch "Contacts of alice@gmail.test"
    Then Kleia was asked to turn off the contacts of "perso"
    And the switch "Contacts of alice@gmail.test" is off

  Scenario: a contacts sign-in refused shows its own message and the switch stays off
    Given Kleia has the connected accounts
      | account | address          | kind   | on  |
      | perso   | alice@gmail.test | google | off |
    And turning on the contacts of "perso" fails with the code "contacts.scope_missing"
    And the user opened Settings › Contacts
    When the user turns on the switch "Contacts of alice@gmail.test"
    Then the error "The contacts of “perso” were not allowed. Turn them on again and allow the contacts; the mail and the calendar keep working." is shown
    And the switch "Contacts of alice@gmail.test" is off

  Scenario: without a connected account, the section says so
    Given Kleia has no connected Gmail or Outlook account
    When the user opens Settings › Contacts
    Then the section shows "No Gmail or Outlook account is connected. Add one in Settings › Emails first."
