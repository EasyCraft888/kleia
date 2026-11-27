# language: en
@E29-5
Feature: Calendar tools
  The assistant reads the user's calendars with calendar.list,
  calendar.search and calendar.read, and changes them with calendar.create,
  calendar.update and calendar.delete (ADR 0080). The tools ask every
  enabled calendar account, whatever its kind, and merge the answers by
  start. Recurring events are read as their occurrences in a window: by
  default the start of today to 7 days later, in the user's zone; a window
  spans at most 92 days and returns at most 200 events, the truncation being
  reported. The results echo the window, the current time and the user's
  zone, since the system prompt carries no date. A time without an offset is
  floating: it is refused.

  Everything an event holds is third-party content: a read result taints the
  conversation, as the source "calendar", and the reads run without approval.
  A write asks the user every time, once only: it can notify attendees from
  the user's address. Before the approval, an update or a delete reads the
  event it applies to, once, and shows it; it applies to one occurrence or
  to the whole series, as the model says, and the event it writes is the one
  shown, at its version: an event changed since is never overwritten. A
  read-only calendar, or an account whose kind cannot write, is refused
  before anything is asked. A series keeps its first date: a new start and
  end change only its time of day and its length.

  Background:
    Given the user's time zone is "Europe/Paris" and the calendar clock reads 2026-11-30T08:00:00+01:00
    And the calendar account "work" holds the calendar "Work" with the events:
      | title          | start                     | end                       | recurring | availability  | attendees                |
      | Weekly sync    | 2026-11-30T10:00:00+01:00 | 2026-11-30T10:30:00+01:00 | yes       | busy          |                          |
      | Offsite        | 2026-12-02                | 2026-12-04                | no        | out_of_office |                          |
      | Weekly sync    | 2026-12-07T10:00:00+01:00 | 2026-12-07T10:30:00+01:00 | yes       | busy          |                          |
      | Quarter review | 2026-12-15T14:00:00+01:00 | 2026-12-15T15:00:00+01:00 | no        | tentative     | Dana <dana@example.test> |

  Scenario: calendar.delete of a recurring occurrence with apply=series shows the series in the approval and deletes the series
    When the model calls "calendar.delete" on the occurrence "Weekly sync" of 2026-12-07 with {"apply": "series"}
    Then a calendar approval was asked for "calendar.delete", showing:
      | detail         | value                     |
      | eventTitle     | Weekly sync               |
      | eventStart     | 2026-11-30T10:00:00+01:00 |
      | eventCalendar  | Work                      |
      | eventRecurring | true                      |
      | apply          | series                    |
    And the calendar approval offered the scope "once" only
    And the calendar call succeeds
    And the account "work" deleted the series "Weekly sync", at the version it showed
    And the account "work" holds no occurrence of "Weekly sync"

  Scenario: calendar.delete of one occurrence leaves the rest of its series
    When the model calls "calendar.delete" on the occurrence "Weekly sync" of 2026-12-07 with {"apply": "occurrence"}
    Then a calendar approval was asked for "calendar.delete", showing:
      | detail         | value                     |
      | eventStart     | 2026-12-07T10:00:00+01:00 |
      | eventRecurring | true                      |
      | apply          | occurrence                |
    And the calendar call succeeds
    And the account "work" holds the occurrences of "Weekly sync" on 2026-11-30 only

  Scenario: calendar.list reads the occurrences from the start of today to 7 days later, in the user's zone
    When the model calls "calendar.list" with {}
    Then the calendar call succeeds, without approval
    And the model sees the calendar window 2026-11-30T00:00:00+01:00 to 2026-12-07T00:00:00+01:00, now 2026-11-30T08:00:00+01:00, zone "Europe/Paris"
    And the model sees the calendar events, in order:
      | title       | start                     | end                       | allDay | availability  | recurring |
      | Weekly sync | 2026-11-30T10:00:00+01:00 | 2026-11-30T10:30:00+01:00 | no     | busy          | yes       |
      | Offsite     | 2026-12-02                | 2026-12-04                | yes    | out_of_office | no        |
    And the calendar result taints the conversation as "calendar"

  Scenario: an all-day event of the day before the window is not read, east of UTC
    Given the calendar account "work" also holds the read-only calendar "Holidays" with the event "Day before" on 2026-11-29
    When the model calls "calendar.list" with {"from": "2026-11-30", "to": "2026-12-01"}
    Then the calendar call succeeds, without approval
    And the model sees the calendar events, in order:
      | title       | start                     | end                       | allDay | availability | recurring |
      | Weekly sync | 2026-11-30T10:00:00+01:00 | 2026-11-30T10:30:00+01:00 | no     | busy         | yes       |

  Scenario: the calendar source can be told not to taint the conversation
    Given the user's contamination settings ignore the source "calendar"
    When the model calls "calendar.list" with {}
    Then the calendar call succeeds, without approval
    And the calendar result is external content that does not taint the conversation

  Scenario: two accounts are merged by start, and an account that does not answer is reported by its code
    Given the calendar account "home" holds the calendar "Family" with the events:
      | title          | start                     | end                       | recurring | availability | attendees |
      | Dentist        | 2026-12-01T09:00:00+01:00 | 2026-12-01T09:30:00+01:00 | no        | busy         |           |
    And the calendar account "club" does not answer
    When the model calls "calendar.list" with {}
    Then the calendar call succeeds, without approval
    And the model sees the calendar events, in order:
      | title       | start                     | end                       | allDay | availability  | recurring |
      | Weekly sync | 2026-11-30T10:00:00+01:00 | 2026-11-30T10:30:00+01:00 | no     | busy          | yes       |
      | Dentist     | 2026-12-01T09:00:00+01:00 | 2026-12-01T09:30:00+01:00 | no     | busy          | no        |
      | Offsite     | 2026-12-02                | 2026-12-04                | yes    | out_of_office | no        |
    And the model sees the calendar account error "club" with the code "calendar.unreachable"

  Scenario: more events than the limit are cut, and the cut is reported
    When the model calls "calendar.list" with {"from": "2026-11-30", "to": "2026-12-31", "limit": 2}
    Then the calendar call succeeds, without approval
    And the model sees 2 calendar events, and the limits {"limit": 2, "truncated": true}

  Scenario: calendar.search matches the attendees, even on a server that does not filter on the text
    When the model calls "calendar.search" with {"text": "dana", "from": "2026-12-01", "to": "2026-12-31"}
    Then the calendar call succeeds, without approval
    And the model sees the calendar events, in order:
      | title          | start                     | end                       | allDay | availability | recurring |
      | Quarter review | 2026-12-15T14:00:00+01:00 | 2026-12-15T15:00:00+01:00 | no     | tentative    | no        |

  Scenario: calendar.read opens the series of an occurrence
    When the model calls "calendar.read" on the series "Weekly sync"
    Then the calendar call succeeds, without approval
    And the model reads the calendar event "Weekly sync", recurring, starting 2026-11-30T10:00:00+01:00
    And the calendar result taints the conversation as "calendar"

  Scenario Outline: a time without an offset, or a window too long, is refused before anything is asked
    When the model calls "<tool>" with <arguments>
    Then the calendar call is refused as invalid arguments
    And no calendar approval was asked

    Examples:
      | tool            | arguments                                                                                       |
      | calendar.list   | {"from": "2026-11-30T09:00:00"}                                                                 |
      | calendar.list   | {"from": "2026-11-01", "to": "2027-02-02"}                                                      |
      | calendar.create | {"title": "Lunch", "start": "2026-12-01T12:00:00", "end": "2026-12-01T13:00:00"}                |
      | calendar.create | {"title": "Lunch", "start": "2026-12-01", "end": "2026-12-01T13:00:00+01:00"}                   |

  Scenario: a write on an event names what it applies to
    When the model calls "calendar.delete" on the event "Quarter review" with {}
    Then the calendar call is refused as invalid arguments
    And no calendar approval was asked
    And the account "work" holds the event "Quarter review"

  Scenario: calendar.create asks once and writes in the default calendar of the only account
    When the model calls "calendar.create" with {"title": "Lunch with Ana", "start": "2026-12-01T12:00:00+01:00", "end": "2026-12-01T13:00:00+01:00", "attendees": ["ana@example.test"]}
    Then a calendar approval was asked for "calendar.create", showing:
      | detail        | value                     |
      | eventTitle    | Lunch with Ana            |
      | eventStart    | 2026-12-01T12:00:00+01:00 |
      | eventCalendar | Work                      |
    And the calendar approval offered the scope "once" only
    And the calendar approval names the account "work"
    And the calendar call succeeds
    And the account "work" holds the event "Lunch with Ana" in the calendar "Work", from 2026-12-01T11:00:00Z to 2026-12-01T12:00:00Z in the zone "Europe/Paris", with the attendee "ana@example.test"

  Scenario: an event changed since the approval was asked is not overwritten
    Given the event "Quarter review" of "work" changes while the approval is open
    When the model calls "calendar.update" on the event "Quarter review" with {"apply": "occurrence", "patch": {"title": "Q4 review"}}
    Then a calendar approval was asked for "calendar.update", showing:
      | detail     | value          |
      | eventTitle | Quarter review |
    And the calendar call fails with the code "calendar.event_changed"
    And the account "work" holds the event "Quarter review"

  Scenario: an update writes the patch at the version it showed
    When the model calls "calendar.update" on the event "Quarter review" with {"apply": "occurrence", "patch": {"title": "Q4 review", "start": "2026-12-16", "end": "2026-12-17"}}
    Then the calendar call succeeds
    And the account "work" holds the all-day event "Q4 review" on 2026-12-16

  Scenario: a read-only calendar is refused before anything is asked
    Given the calendar account "work" also holds the read-only calendar "Holidays" with the event "Bank holiday" on 2026-12-25
    When the model calls "calendar.delete" on the event "Bank holiday" with {"apply": "occurrence"}
    Then the calendar call fails with the code "calendar.read_only" naming the account "work"
    And no calendar approval was asked
    And the account "work" holds the event "Bank holiday"

  Scenario: calendar.create in a read-only calendar is refused before any approval is asked
    Given the calendar account "work" also holds the read-only calendar "Holidays" with the event "Bank holiday" on 2026-12-25
    When the model calls "calendar.create" with {"calendar": "work:cal-Holidays", "title": "Day off", "start": "2026-12-24", "end": "2026-12-25"}
    Then the calendar call fails with the code "calendar.read_only" naming the account "work"
    And no calendar approval was asked
    And the account "work" holds no event "Day off"

  Scenario: a window of 92 calendar days across a change of offset is read
    When the model calls "calendar.list" with {"from": "2026-10-01", "to": "2027-01-01"}
    Then the calendar call succeeds, without approval
    And the model sees the calendar window 2026-10-01T00:00:00+02:00 to 2027-01-01T00:00:00+01:00, now 2026-11-30T08:00:00+01:00, zone "Europe/Paris"

  Scenario: moving a weekly series to 9am keeps its first date
    When the model calls "calendar.update" on the occurrence "Weekly sync" of 2026-12-07 with {"apply": "series", "patch": {"start": "2026-12-07T09:00:00+01:00", "end": "2026-12-07T09:45:00+01:00"}}
    Then a calendar approval was asked for "calendar.update", showing:
      | detail     | value                     |
      | eventStart | 2026-11-30T10:00:00+01:00 |
      | apply      | series                    |
    And the calendar call succeeds
    And the account "work" holds the series "Weekly sync" from 2026-11-30T09:00:00+01:00 to 2026-11-30T09:45:00+01:00

  Scenario: a timed series is not turned into an all-day one
    When the model calls "calendar.update" on the occurrence "Weekly sync" of 2026-12-07 with {"apply": "series", "patch": {"start": "2026-12-07", "end": "2026-12-08"}}
    Then the calendar call is refused as invalid arguments
    And no calendar approval was asked

  Scenario: an account whose kind cannot write is refused before anything is asked
    Given the calendar account "shared" of a kind without an editor holds the calendar "Shared" with the events:
      | title    | start                     | end                       | recurring | availability | attendees |
      | Standup  | 2026-12-01T09:00:00+01:00 | 2026-12-01T09:15:00+01:00 | no        | busy         |           |
    When the model calls "calendar.delete" on the event "Standup" with {"apply": "occurrence"}
    Then the calendar call fails with the code "calendar.read_only" naming the account "shared"
    And no calendar approval was asked

  Scenario: an event reference of an earlier account of the same name is refused
    Given the calendar account "work" was removed and added again since the model read "Quarter review"
    When the model calls "calendar.read" on the event "Quarter review"
    Then the calendar call is refused as invalid arguments, with the code "calendar.unknown_account"
