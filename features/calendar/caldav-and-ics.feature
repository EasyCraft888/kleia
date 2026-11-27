# language: en
@E29-4
Feature: CalDAV servers and local .ics files
  Two calendar sources are added by hand from the calendar module's
  "Add an account" form (ADR 0080, § CalDAV and .ics). A CalDAV account
  gives the server's https:// address, a username and a password: the
  connect step finds the calendars (RFC 6764) and the user picks the
  default one; the password goes to the system keychain, never to
  config.yaml. Events are read and written over HTTPS only, each write
  sent with the ETag it was read with. An .ics account names a file, or a
  folder whose .ics files are read: the path must be in an allowed folder,
  when saved and at every read; it is read-only, and read again on every
  call.

  The CalDAV server is faked over TLS on loopback (caldavtest), and the
  .ics files are written to a temporary folder. Nothing reaches the
  network.

  Background:
    Given the allowed folder "Calendars"

  Scenario: an event read from an .ics file in an allowed folder
    Given the file "Calendars/team.ics" holds the event "Team stand-up" on 2026-11-30 from 09:00 to 09:15 UTC
    And the user added the .ics account "team" for "Calendars/team.ics"
    When Kleia lists the events of the calendar "team" from 2026-11-30 to 2026-12-01
    Then the events listed are "Team stand-up"
    And the calendar "team" is read-only

  Scenario: the .ics files of a folder are read, not those of its subfolders
    Given the file "Calendars/team.ics" holds the event "Team stand-up" on 2026-11-30 from 09:00 to 09:15 UTC
    And the file "Calendars/family.ics" holds the event "Dentist" on 2026-11-30 from 17:00 to 17:30 UTC
    And the file "Calendars/old/2025.ics" holds the event "Archived" on 2026-11-30 from 10:00 to 11:00 UTC
    And the user added the .ics account "local" for "Calendars"
    When Kleia lists the events of the calendar "local" from 2026-11-30 to 2026-12-01
    Then the events listed are "Team stand-up, Dentist"

  Scenario: an .ics file edited since is seen at the next call
    Given the file "Calendars/team.ics" holds the event "Team stand-up" on 2026-11-30 from 09:00 to 09:15 UTC
    And the user added the .ics account "team" for "Calendars/team.ics"
    And Kleia listed the events of the calendar "team" from 2026-11-30 to 2026-12-01
    When the file "Calendars/team.ics" is edited to hold the event "Stand-up moved" on 2026-11-30 from 10:00 to 10:15 UTC
    And Kleia lists the events of the calendar "team" from 2026-11-30 to 2026-12-01
    Then the events listed are "Stand-up moved"

  Scenario: an .ics path outside the allowed folders is refused when saved
    Given the file "Elsewhere/secret.ics" holds the event "Secret" on 2026-11-30 from 09:00 to 09:15 UTC
    When the user adds the .ics account "secret" for "Elsewhere/secret.ics"
    Then adding the account is refused with the code "calendar.path_not_allowed" naming the account "secret"
    And the configuration file holds no calendar account

  Scenario: an .ics folder no longer allowed is refused at the next read
    Given the file "Calendars/team.ics" holds the event "Team stand-up" on 2026-11-30 from 09:00 to 09:15 UTC
    And the user added the .ics account "team" for "Calendars/team.ics"
    When the folder "Calendars" is no longer allowed
    And Kleia tries to list the events of the calendar "team" from 2026-11-30 to 2026-12-01
    Then listing the events is refused with the code "calendar.path_not_allowed" naming the account "team"

  Scenario: a write on an .ics calendar is refused
    Given the file "Calendars/team.ics" holds the event "Team stand-up" on 2026-11-30 from 09:00 to 09:15 UTC
    And the user added the .ics account "team" for "Calendars/team.ics"
    When Kleia asks to write to the calendar "team"
    Then the write is refused with the code "calendar.read_only" naming the account "team"
    And the file "Calendars/team.ics" is unchanged

  Scenario: a CalDAV account is connected from the settings, its password in the keychain
    Given the CalDAV server, faked on loopback, of "alice" with the password "s3cret" has the calendars "Work" and "Holidays (read-only)"
    When the user connects the CalDAV account "dav" of "alice" with the password "s3cret"
    Then the connect step offers the default calendar "Work"
    When the user saves the CalDAV account "dav"
    Then the configuration file holds the CalDAV account "dav" with the default calendar "Work", and no password
    And the system keychain holds the password "s3cret" under "module/calendar/accounts/dav/password"

  Scenario Outline: a CalDAV address that is not https is refused before anything is sent
    Given the CalDAV server, faked on loopback, of "alice" with the password "s3cret" has the calendars "Work"
    When the user <does> the CalDAV account "dav" at "http://" with the password "s3cret"
    Then it is refused with the code "calendar.tls_required" naming the account "dav"
    And the CalDAV server received no request
    And the configuration file holds no calendar account

    Examples:
      | does     |
      | connects |
      | saves    |

  Scenario: a CalDAV account reads events, recurring ones expanded locally
    Given the CalDAV server, faked on loopback, of "alice" with the password "s3cret" has the calendars "Work"
    And the CalDAV calendar "Work" holds the daily event "Team stand-up" from 2026-11-30 09:00 to 09:15 UTC, 3 times
    And the CalDAV calendar "Work" holds the event "Lunch with Bob" on 2026-12-01 from 12:00 to 13:00 UTC
    And the user connected and saved the CalDAV account "dav" of "alice" with the password "s3cret"
    When Kleia lists the events of the calendar "dav" from 2026-11-30 to 2026-12-02
    Then the events listed are "Team stand-up, Team stand-up, Lunch with Bob"
    And the CalDAV server was never asked to expand the events

  Scenario: a CalDAV account writes events with the ETag they were read with
    Given the CalDAV server, faked on loopback, of "alice" with the password "s3cret" has the calendars "Work"
    And the CalDAV calendar "Work" holds the daily event "Team stand-up" from 2026-11-30 09:00 to 09:15 UTC, 3 times
    And the user connected and saved the CalDAV account "dav" of "alice" with the password "s3cret"
    When Kleia creates in the calendar "dav" the event "Review" on 2026-12-03 from 14:00 to 15:00 UTC
    And Kleia renames the occurrence of "Team stand-up" on 2026-12-01 to "Stand-up (Bob leads)"
    And Kleia deletes the occurrence of "Team stand-up" on 2026-12-02
    And Kleia lists the events of the calendar "dav" from 2026-11-30 to 2026-12-04
    Then the events listed are "Team stand-up, Stand-up (Bob leads), Review"
    And every write the CalDAV server received carried an If-Match or an If-None-Match

  Scenario: a CalDAV event changed since it was read is not overwritten
    Given the CalDAV server, faked on loopback, of "alice" with the password "s3cret" has the calendars "Work"
    And the CalDAV calendar "Work" holds the event "Lunch with Bob" on 2026-12-01 from 12:00 to 13:00 UTC
    And the user connected and saved the CalDAV account "dav" of "alice" with the password "s3cret"
    And Kleia listed the events of the calendar "dav" from 2026-12-01 to 2026-12-02
    When another client changes the event "Lunch with Bob" on the CalDAV server
    And Kleia renames the event "Lunch with Bob" it read to "Lunch moved"
    Then the write is refused with the code "calendar.event_changed"
    And the CalDAV event "Lunch with Bob" is as the other client left it

  Scenario: a CalDAV series moved keeps its changed and its deleted occurrences
    Given the CalDAV server, faked on loopback, of "alice" with the password "s3cret" has the calendars "Work"
    And the CalDAV calendar "Work" holds the daily event "Team stand-up" from 2026-11-30 09:00 to 09:15 UTC, 4 times
    And the user connected and saved the CalDAV account "dav" of "alice" with the password "s3cret"
    And Kleia renames the occurrence of "Team stand-up" on 2026-12-01 to "Stand-up (Bob leads)"
    And Kleia deletes the occurrence of "Team stand-up" on 2026-12-02
    When Kleia moves the series of "Team stand-up" one hour later
    And Kleia lists the events of the calendar "dav" from 2026-11-30 to 2026-12-04
    Then the events listed are "Team stand-up, Stand-up (Bob leads), Team stand-up"

  Scenario: a CalDAV server that sends the discovery to another host is refused, the password kept
    Given the CalDAV server, faked on loopback, of "alice" with the password "s3cret" has the calendars "Work"
    And the CalDAV server redirects every address to another host
    When the user connects the CalDAV account "dav" at "https://" with the password "s3cret"
    Then it is refused with the code "calendar.discovery_failed" naming the account "dav"

  Scenario: a CalDAV server that answers weak ETags is read and written
    Given the CalDAV server, faked on loopback, of "alice" with the password "s3cret" has the calendars "Work"
    And the CalDAV calendar "Work" holds the event "Lunch with Bob" on 2026-12-01 from 12:00 to 13:00 UTC
    And the user connected and saved the CalDAV account "dav" of "alice" with the password "s3cret"
    And the CalDAV server answers weak ETags
    And Kleia listed the events of the calendar "dav" from 2026-12-01 to 2026-12-02
    When Kleia renames the event "Lunch with Bob" it read to "Lunch moved"
    And Kleia lists the events of the calendar "dav" from 2026-12-01 to 2026-12-02
    Then the events listed are "Lunch moved"
