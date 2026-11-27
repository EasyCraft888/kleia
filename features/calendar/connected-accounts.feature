# language: en
@E29-2
Feature: Turning on the calendar of a connected Gmail or Outlook account
  The calendar of a connected Gmail or Outlook account is an account of the
  calendar module of its own (ADR 0080), off by default. Turning it on in
  Settings › Calendar signs in once more, in the system browser, asking
  the calendar scopes only, with the email address as the login hint: the
  calendar gets a refresh token of its own, in the system keychain, never
  in config.yaml. The email account and its token are never written: a
  calendar refused, or turned off, leaves the mail as it was.

  Google and Microsoft are faked on loopback, their authorization servers,
  the Calendar API and Microsoft Graph, and so is the system browser: it
  follows the consent page back to Kleia, as after the user's click.
  Nothing reaches the network.

  Background:
    Given Google and Microsoft, faked on loopback, know the Google account "alice@gmail.test" and the Microsoft account "alice@contoso.test"
    And the email settings hold the connected Gmail account "perso" of "alice@gmail.test"
    And the email settings hold the connected Outlook account "work" of "alice@contoso.test" on the app "outlook-app-1" of the tenant "contoso.test"

  Scenario: turning the calendar on for a connected Gmail account creates a calendar account and leaves the mail account unchanged
    When the user turns on, in Settings › Calendar, the calendar of "perso"
    Then the calendar of "perso" is on in Settings › Calendar
    And the browser was opened once, on Google's consent page for Kleia's client, asking only "calendar.events" and "calendar.calendarlist.readonly" for the login hint "alice@gmail.test"
    And the configuration file holds the calendar account "perso" of kind "google" for "alice@gmail.test", and no secret
    And the system keychain holds the calendar's own refresh token for "alice@gmail.test" under "module/calendar/accounts/perso/refreshtoken"
    And the email account "perso" and its refresh token are as they were before

  Scenario: the calendar of a connected account is off by default
    When the user opens Settings › Calendar
    Then Settings › Calendar lists the calendars:
      | account | address            | kind      | on  |
      | perso   | alice@gmail.test   | google    | off |
      | work    | alice@contoso.test | microsoft | off |
    And the configuration file holds no calendar account

  Scenario: turning the calendar on for a connected Outlook account signs the user's own app in with the calendar scopes only
    When the user turns on, in Settings › Calendar, the calendar of "work"
    Then the calendar of "work" is on in Settings › Calendar
    And the browser was opened once, on Microsoft's consent page of the tenant "contoso.test" for the app "outlook-app-1", asking only "offline_access", "User.Read" and "Calendars.ReadWrite" for the login hint "alice@contoso.test"
    And the configuration file holds the calendar account "work" of kind "microsoft" for "alice@contoso.test" on the app "outlook-app-1" of the tenant "contoso.test", and no secret
    And the system keychain holds the calendar's own refresh token for "alice@contoso.test" under "module/calendar/accounts/work/refreshtoken"
    And the email account "work" and its refresh token are as they were before

  Scenario Outline: a calendar sign-in that does not give the calendar is refused with its own code, writes nothing, and leaves the mail
    Given <in the browser>
    When the user turns on, in Settings › Calendar, the calendar of "<account>"
    Then turning the calendar on is refused with the code "<code>" naming the account "<account>"
    And the calendar of "<account>" is off in Settings › Calendar
    And the configuration file and the system keychain hold nothing of the calendar
    And the email account "<account>" and its refresh token are as they were before

    Examples:
      | account | in the browser                                         | code                      |
      | perso   | the user signs in to Google as "carol@gmail.test"      | calendar.account_mismatch |
      | work    | the user signs in to Microsoft as "carol@contoso.test" | calendar.account_mismatch |
      | perso   | the user unticks the calendar in Google's consent page | calendar.scope_missing    |
      | work    | the Outlook app was not given the Calendar permission  | calendar.scope_missing    |
      | perso   | the user refuses the access in the consent page        | calendar.sign_in_denied   |

  Scenario: turning the calendar off deletes the calendar account and its token, and leaves the mail
    Given the user turned on, in Settings › Calendar, the calendar of "perso"
    When the user turns off, in Settings › Calendar, the calendar of "perso"
    Then the calendar of "perso" is off in Settings › Calendar
    And the configuration file and the system keychain hold nothing of the calendar
    And the email account "perso" and its refresh token are as they were before

  Scenario: a calendar left for another address under the same id is shown mismatched, and turning it on signs the new address in
    Given the user turned on, in Settings › Calendar, the calendar of "perso"
    And the email settings hold the connected Gmail account "perso" of "bob@gmail.test"
    And the user signs in to Google as "bob@gmail.test"
    When the user opens Settings › Calendar
    Then the calendar of "perso" is off in Settings › Calendar with the code "calendar.account_mismatch"
    When the user turns on, in Settings › Calendar, the calendar of "perso"
    Then the calendar of "perso" is on in Settings › Calendar
    And the configuration file holds the calendar account "perso" of kind "google" for "bob@gmail.test", and no secret
    And the system keychain holds the calendar's own refresh token for "bob@gmail.test" under "module/calendar/accounts/perso/refreshtoken"

  Scenario: a calendar account of another source holding the id is refused before any sign-in
    Given the configuration file holds a calendar account "perso" of kind "ics"
    When the user turns on, in Settings › Calendar, the calendar of "perso"
    Then turning the calendar on is refused with the code "calendar.account_id_taken" naming the account "perso"
    And the browser was never opened

  Scenario Outline: a calendar turned on reads its events with its own token, never the mail's
    Given the user turned on, in Settings › Calendar, the calendar of "<account>"
    And the <provider> calendar of "<address>" holds the event "Team stand-up" on 2026-11-30 from 09:00 to 09:15 UTC
    When Kleia lists the events of the calendar "<account>" from 2026-11-30 to 2026-12-01
    Then the events listed are "Team stand-up"
    And the <provider> calendar API was only called with access tokens of the calendar's own refresh token

    Examples:
      | account | address            | provider  |
      | perso   | alice@gmail.test   | Google    |
      | work    | alice@contoso.test | Microsoft |
