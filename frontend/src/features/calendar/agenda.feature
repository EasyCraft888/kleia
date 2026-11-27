# language: en
@E29-7
Feature: The agenda panel
  The "Calendar" panel lists the events of every enabled calendar source,
  from the start of today to seven days later, grouped by day. The window,
  the clock and the user's zone are the backend's, never the browser's. Each
  event shows its time or "All day", its title, its location and its
  calendar with its account, in plain text: there is no detail view and no
  editing. A source that fails shows its own message; the others still show.

  Background:
    Given it is "2026-11-27T10:30:00+01:00" in the zone "Europe/Paris"

  Scenario: the agenda groups the events of two sources by day
    Given the calendar sources hold:
      | account | calendar | title         | start                     | end                       | location        |
      | home    | Family   | Dentist       | 2026-11-28T15:00:00+01:00 | 2026-11-28T16:00:00+01:00 | 12 rue de Paris |
      | work    | Team     | Offsite       | 2026-11-27                | 2026-11-28                |                 |
      | work    | Team     | Stand-up      | 2026-11-27T11:00:00+01:00 | 2026-11-27T11:15:00+01:00 |                 |
      | home    | Family   | Lunch with Bo | 2026-12-01T12:30:00+01:00 | 2026-12-01T13:30:00+01:00 |                 |
    When the user opens the calendar panel in "en"
    Then the agenda shows, in order:
      | day                           | when              | title         | location        | source        |
      | Today, Friday, November 27    | All day           | Offsite       |                 | Team · work   |
      | Today, Friday, November 27    | 11:00 AM – 11:15 AM | Stand-up    |                 | Team · work   |
      | Tomorrow, Saturday, November 28 | 3:00 PM – 4:00 PM | Dentist     | 12 rue de Paris | Family · home |
      | Tuesday, December 1           | 12:30 PM – 1:30 PM | Lunch with Bo |                | Family · home |

  Scenario: an all-day event shows on each day it covers within the week
    Given the calendar sources hold:
      | account | calendar | title     | start      | end        | location |
      | home    | Family   | Last week | 2026-11-20 | 2026-11-21 |          |
      | work    | Team     | Seminar   | 2026-11-26 | 2026-11-29 |          |
      | home    | Family   | Holidays  | 2026-12-03 | 2026-12-10 |          |
    When the user opens the calendar panel in "en"
    Then the agenda shows, in order:
      | day                             | when    | title    | location | source        |
      | Today, Friday, November 27      | All day | Seminar  |          | Team · work   |
      | Tomorrow, Saturday, November 28 | All day | Seminar  |          | Team · work   |
      | Thursday, December 3            | All day | Holidays |          | Family · home |

  Scenario: a timed event over two days shows the date of its other end
    Given the calendar sources hold:
      | account | calendar | title      | start                     | end                       | location |
      | work    | Team     | Night run  | 2026-11-26T20:00:00+01:00 | 2026-11-27T09:00:00+01:00 |          |
      | home    | Family   | Party      | 2026-11-27T22:00:00+01:00 | 2026-11-28T02:00:00+01:00 |          |
      | home    | Family   | Late movie | 2026-11-28T22:00:00+01:00 | 2026-11-29T00:00:00+01:00 |          |
    When the user opens the calendar panel in "en"
    Then the agenda shows, in order:
      | day                             | when                            | title      | location | source        |
      | Today, Friday, November 27      | Thu, Nov 26, 8:00 PM – 9:00 AM  | Night run  |          | Team · work   |
      | Today, Friday, November 27      | 10:00 PM – Sat, Nov 28, 2:00 AM | Party      |          | Family · home |
      | Tomorrow, Saturday, November 28 | 10:00 PM – 12:00 AM             | Late movie |          | Family · home |

  Scenario: a failing source shows its own message while the others still show
    Given the calendar sources hold:
      | account | calendar | title   | start                     | end                       | location |
      | home    | Family   | Dentist | 2026-11-28T15:00:00+01:00 | 2026-11-28T16:00:00+01:00 |          |
    And the source "nas" fails with the code "calendar.unreachable"
    When the user opens the calendar panel in "en"
    Then the alert says "Some calendars could not be read; the others are shown."
    And the alert says "The calendar of “nas” does not answer."
    And the agenda shows the event "Dentist"

  Scenario: without a calendar source, the panel points to Settings › Calendar
    Given no calendar source is turned on
    When the user opens the calendar panel in "en"
    Then the panel says "No calendar is turned on."
    When the user clicks "Open Settings › Calendar"
    Then Settings › Calendar is opened

  Scenario: an empty week says so
    Given the calendar sources hold no event
    When the user opens the calendar panel in "en"
    Then the panel says "Nothing in the next 7 days."

  Scenario: the agenda in French
    Given the calendar sources hold:
      | account | calendar | title   | start                     | end                       | location |
      | home    | Famille  | Dentist | 2026-11-28T15:00:00+01:00 | 2026-11-28T16:00:00+01:00 |          |
      | work    | Équipe   | Offsite | 2026-11-27                | 2026-11-28                |          |
      | home    | Famille  | Party   | 2026-11-27T22:00:00+01:00 | 2026-11-28T02:00:00+01:00 |          |
    When the user opens the calendar panel in "fr"
    Then the agenda shows, in order:
      | day                          | when          | title   | location | source          |
      | Aujourd’hui, vendredi 27 novembre | Toute la journée | Offsite |     | Équipe · work   |
      | Aujourd’hui, vendredi 27 novembre | 22:00 – sam. 28 nov. à 2:00 | Party | | Famille · home |
      | Demain, samedi 28 novembre   | 15:00 – 16:00 | Dentist |          | Famille · home  |
