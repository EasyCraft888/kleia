# language: en
@E29-3
Feature: The calendar of an app installed on the computer
  On a Mac, Kleia reads and writes the events of the Calendar app; on
  Windows, those of an account of classic Outlook (ADR 0080 § Installed
  apps). It reaches the app through its automation interface only, with
  closed scripts embedded in Kleia (ADR 0029). The kind of an app is
  offered only where the app is installed, found without asking it
  anything: only the user's "Connect" makes the system ask whether Kleia
  may control it. A refused permission, the app gone, and the account
  removed from the app each have their own code.

  Calendar gives a recurring event as its series, which Kleia expands in
  the user's zone; its dictionary cannot change one occurrence alone, so
  Kleia refuses that write as read-only and writes the series. Classic
  Outlook expands the occurrences itself and keeps the change of one as
  an exception of its series.

  The apps are faked behind the automation bridge: no app runs, no Apple
  event is sent, nothing reaches the network. The user's zone is UTC.

  Scenario: a refused automation permission is reported as calendar.automation_denied
    Given Calendar is installed on this Mac with the calendars:
      | id   | name | writable |
      | home | Home | yes      |
    And macOS refuses Kleia the control of Calendar
    When the user connects, in the calendar settings, the Calendar account "mac"
    Then connecting the calendar app is refused with the code "calendar.automation_denied" naming the account "mac"

  Scenario: a refusal in classic Outlook's programmatic-access warning is reported as calendar.automation_denied
    Given classic Outlook is installed on this Windows computer with the account "alice@corp.test" and the calendars:
      | id   | name     | writable |
      | CA01 | Calendar | yes      |
    And the user denies Kleia the calendar in Outlook's programmatic-access warning
    When the user connects, in the calendar settings, the classic Outlook account "work"
    Then connecting the calendar app is refused with the code "calendar.automation_denied" naming the account "work"

  Scenario: Calendar is offered without being asked, and connecting asks it for its calendars only
    Given Calendar is installed on this Mac with the calendars:
      | id   | name | writable |
      | home | Home | yes      |
    Then the settings offer the calendar kind "apple_calendar", but not "outlook_classic"
    And the calendar app was asked nothing
    When the user connects, in the calendar settings, the Calendar account "mac"
    Then the connection offers the app accounts "Calendar"
    And the calendar app was asked for its calendars only

  Scenario: connecting classic Outlook offers its accounts that have an address
    Given classic Outlook is installed on this Windows computer with the account "alice@corp.test" and the calendars:
      | id   | name     | writable |
      | CA01 | Calendar | yes      |
    And classic Outlook also holds an account without an address
    Then the settings offer the calendar kind "outlook_classic", but not "apple_calendar"
    When the user connects, in the calendar settings, the classic Outlook account "work"
    Then the connection offers the app accounts "alice@corp.test"

  Scenario: an app that is not installed is not offered, and its account is calendar.app_unavailable
    Given Calendar is not installed on this Mac
    And the user saved the Calendar account "mac"
    Then the settings offer neither the calendar kind "apple_calendar" nor "outlook_classic"
    When Kleia lists the events of the app account "mac" from 2026-11-30 to 2026-12-01
    Then the calendar app call is refused with the code "calendar.app_unavailable" naming the account "mac"
    And the calendar app was asked nothing

  Scenario: the events of Calendar are read within the window, a series expanded by Kleia
    Given Calendar is installed on this Mac with the calendars:
      | id   | name | writable |
      | home | Home | yes      |
    And the user connected and saved the Calendar account "mac"
    And the calendar "home" holds the event "Dentist" on 2026-11-30 from 11:00 to 12:00
    And the calendar "home" holds the event "Stand-up" every Monday from 2026-11-02 at 09:00 to 09:15
    And the calendar "home" holds the event "Kick-off" on 2026-11-20 from 10:00 to 11:00
    When Kleia lists the events of the app account "mac" from 2026-11-29 to 2026-12-08
    Then the app account lists the events, in order:
      | title    | start            | recurring |
      | Stand-up | 2026-11-30 09:00 | yes       |
      | Dentist  | 2026-11-30 11:00 | no        |
      | Stand-up | 2026-12-07 09:00 | yes       |

  Scenario: the events of classic Outlook are read within the window, expanded by Outlook
    Given classic Outlook is installed on this Windows computer with the account "alice@corp.test" and the calendars:
      | id   | name     | writable |
      | CA01 | Calendar | yes      |
    And the user connected and saved the classic Outlook account "work"
    And the calendar "CA01" holds the event "Review" every day from 2026-11-29 at 14:00 to 14:30
    And the calendar "CA01" holds the event "1:1" on 2026-12-01 from 10:00 to 11:00
    When Kleia lists the events of the app account "work" from 2026-11-30 to 2026-12-02
    Then the app account lists the events, in order:
      | title  | start            | recurring |
      | Review | 2026-11-30 14:00 | yes       |
      | 1:1    | 2026-12-01 10:00 | no        |
      | Review | 2026-12-01 14:00 | yes       |

  Scenario Outline: an event is created, changed and deleted through the app
    Given <the app is installed> with the account "alice@corp.test" and the calendars:
      | id   | name     | writable |
      | <id> | Calendar | yes      |
    And the user connected and saved the <app> account "<account>"
    When Kleia creates in the account "<account>" the event "Dentist" on 2026-11-30 from 09:00 to 10:00
    Then the app holds the event "Dentist" on 2026-11-30 from 09:00 to 10:00
    When Kleia renames the event "Dentist" of the account "<account>" to "Dentist (moved)" and moves it to 11:00 to 12:00
    Then the app holds the event "Dentist (moved)" on 2026-11-30 from 11:00 to 12:00
    When Kleia deletes the event "Dentist (moved)" of the account "<account>"
    Then the app holds no event

    Examples:
      | the app is installed                                  | app             | account | id   |
      | Calendar is installed on this Mac                     | Calendar        | mac     | home |
      | classic Outlook is installed on this Windows computer | classic Outlook | work    | CA01 |

  Scenario Outline: one occurrence or the whole series of a classic Outlook event is changed
    Given classic Outlook is installed on this Windows computer with the account "alice@corp.test" and the calendars:
      | id   | name     | writable |
      | CA01 | Calendar | yes      |
    And the user connected and saved the classic Outlook account "work"
    And the calendar "CA01" holds the event "Review" every day from 2026-11-30 at 14:00 to 14:30
    When Kleia renames the <apply> of the occurrence of "Review" on 2026-12-01 of the account "work" to "Design review"
    Then the app account "work" lists from 2026-11-30 to 2026-12-03 the titles "<titles>"

    Examples:
      | apply      | titles                                      |
      | occurrence | Review, Design review, Review               |
      | series     | Design review, Design review, Design review |

  Scenario: one occurrence of a recurring Calendar event cannot be changed alone, its series can
    Given Calendar is installed on this Mac with the calendars:
      | id   | name | writable |
      | home | Home | yes      |
    And the user connected and saved the Calendar account "mac"
    And the calendar "home" holds the event "Review" every day from 2026-11-30 at 14:00 to 14:30
    When Kleia renames the occurrence of the occurrence of "Review" on 2026-12-01 of the account "mac" to "Design review"
    Then the calendar app call is refused with the code "calendar.read_only" naming the account "mac"
    When Kleia renames the series of the occurrence of "Review" on 2026-12-01 of the account "mac" to "Design review"
    Then the app account "mac" lists from 2026-11-30 to 2026-12-03 the titles "Design review, Design review, Design review"

  Scenario: the model's change of one occurrence of a Calendar event is refused before any approval
    Given Calendar is installed on this Mac with the calendars:
      | id   | name | writable |
      | home | Home | yes      |
    And the user connected and saved the Calendar account "mac"
    And the calendar "home" holds the event "Review" every day from 2026-11-30 at 14:00 to 14:30
    When the model calls "calendar.update" to rename the occurrence of the occurrence of "Review" on 2026-12-01 of the account "mac" to "Design review"
    Then the calendar app call is refused with the code "calendar.read_only" naming the account "mac"
    And no approval was asked for the calendar app
    And the calendar app was not asked to write

  Scenario: an all-day occurrence of a Calendar series reads back by its reference east of UTC
    Given Calendar is installed on this Mac with the calendars:
      | id   | name | writable |
      | home | Home | yes      |
    And the user's zone is "Europe/Paris"
    And the user connected and saved the Calendar account "mac"
    And the calendar "home" holds the all-day event "Gym day" every week from 2026-11-30
    When the model calls "calendar.read" on the occurrence of "Gym day" on 2026-12-07 of the account "mac"
    Then the model reads the all-day event "Gym day" on 2026-12-07

  Scenario: an event of a read-only calendar cannot be changed
    Given Calendar is installed on this Mac with the calendars:
      | id       | name     | writable |
      | home     | Home     | yes      |
      | holidays | Holidays | no       |
    And the user connected and saved the Calendar account "mac"
    And the calendar "holidays" holds the event "Christmas" on 2026-12-25 from 00:00 to 23:59
    When Kleia deletes the event "Christmas" of the account "mac"
    Then the calendar app call is refused with the code "calendar.read_only" naming the account "mac"
    And the app holds the event "Christmas" on 2026-12-25 from 00:00 to 23:59

  Scenario: an account removed from classic Outlook is calendar.app_account_missing
    Given classic Outlook is installed on this Windows computer with the account "alice@corp.test" and the calendars:
      | id   | name     | writable |
      | CA01 | Calendar | yes      |
    And the user connected and saved the classic Outlook account "work"
    And the account "alice@corp.test" was removed from classic Outlook
    When Kleia lists the events of the app account "work" from 2026-11-30 to 2026-12-01
    Then the calendar app call is refused with the code "calendar.app_account_missing" naming the account "work"
