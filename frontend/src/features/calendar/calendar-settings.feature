# language: en
@E29-2
Feature: Settings › Calendar
  On the page of the calendar module (Settings › Calendar), the user sees
  the connected Gmail and Outlook accounts, each with a switch for its
  calendar, off by default. Turning one on signs in again in the browser,
  asking the calendar only; turning it off deletes the calendar account.
  The email account is never changed. A refusal shows its own message.

  Scenario: the connected accounts are listed, their calendar off by default
    Given Kleia has the connected accounts
      | account | address            | kind      | on  |
      | perso   | alice@gmail.test   | google    | off |
      | work    | alice@contoso.test | microsoft | off |
    When the user opens Settings › Calendar
    Then the switch "Calendar of alice@gmail.test" is off
    And the switch "Calendar of alice@contoso.test" is off
    And the row "Calendar of alice@contoso.test" says "Outlook calendar"

  Scenario: turning a calendar on asks Kleia to sign it in, then shows it on
    Given Kleia has the connected accounts
      | account | address          | kind   | on  |
      | perso   | alice@gmail.test | google | off |
    And the user opened Settings › Calendar
    When the user turns on the switch "Calendar of alice@gmail.test"
    Then Kleia was asked to turn on the calendar of "perso"
    And the switch "Calendar of alice@gmail.test" is on

  Scenario: turning a calendar off asks Kleia to delete it, then shows it off
    Given Kleia has the connected accounts
      | account | address          | kind   | on |
      | perso   | alice@gmail.test | google | on |
    And the user opened Settings › Calendar
    When the user turns off the switch "Calendar of alice@gmail.test"
    Then Kleia was asked to turn off the calendar of "perso"
    And the switch "Calendar of alice@gmail.test" is off

  Scenario: a calendar sign-in refused shows its own message and the switch stays off
    Given Kleia has the connected accounts
      | account | address          | kind   | on  |
      | perso   | alice@gmail.test | google | off |
    And turning on the calendar of "perso" fails with the code "calendar.scope_missing"
    And the user opened Settings › Calendar
    When the user turns on the switch "Calendar of alice@gmail.test"
    Then the error "The calendar of “perso” was not allowed. Turn it on again and allow the calendar; the mail keeps working." is shown
    And the switch "Calendar of alice@gmail.test" is off

  Scenario: without a connected account, the section says so
    Given Kleia has no connected Gmail or Outlook account
    When the user opens Settings › Calendar
    Then the section shows "No Gmail or Outlook account is connected. Add one in Settings › Emails first."
