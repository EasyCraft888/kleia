# Calendar

Kleia shows your events in a panel of its own, and the assistant can list,
search, create, change and delete them for you. Every change it makes asks
for your approval first ([Approving actions](validation.md)).

## Your calendar sources

The calendar module reads every source you turn on, whatever its kind,
in **Settings › Calendar**:

- **The calendar of a Gmail or Outlook account**: the account is already
  connected for the mail; its calendar is off until you turn it on, with a
  sign-in of its own. See [Gmail](gmail.md#turn-the-calendar-on) and
  [Outlook](outlook.md#turn-the-calendar-on).
- **The calendar app of this computer**: Calendar on a Mac, classic
  Outlook on Windows. See [Calendar and classic Outlook
  calendars](calendar-app.md).
- **A CalDAV server** (iCloud, Fastmail, Nextcloud…) or **an .ics file or
  folder**. See [CalDAV and .ics calendars](caldav-ics.md).

The page has two parts:

- **Calendar sources** lists every source and adds the ones you set up
  yourself: click **Add an account**, choose the kind (CalDAV server,
  iCalendar file, Calendar (Mac), Outlook calendar (classic, Windows)) and
  fill in the form. **Remove** deletes a source, after a confirmation that
  names it; the events stay where they are.
- **Calendars of the connected accounts** has a switch for the calendar of
  each Gmail or Outlook account. Turning it off deletes the calendar's
  sign-in; the mail keeps working.

## The Calendar panel

**Calendar**, in the sidebar, opens your agenda in the side panel: the
events of every source turned on, from the start of today to seven days
later, grouped by day. Each event shows:

- its time, in your time zone, or **All day**;
- its title and its location;
- its calendar and the source it comes from.

An all-day event that lasts several days shows under each of its days in
the week. A timed event that runs past midnight shows under the day it
starts, with the date beside its end time (for example "10:00 PM – Sat,
Nov 28, 2:00 AM"); one that started before today shows under today, with
the date beside its start time.

The days and times are those of your computer's time zone, as Kleia reads
it. The list is loaded when you open the panel; **Refresh** loads it again.

The panel only shows: it has no detail view, and it changes nothing. To
create or change an event, ask the assistant in a conversation. Showing an
event in the panel never brings it into a conversation.

An event is untrusted content: its title and location are shown as plain
text, on one line, and its description and attendees are not shown.

When a source does not answer, a banner names it with the reason, and the
events of the other sources are listed. Without any source turned on, the
panel says so and offers an **Open Settings › Calendar** button.
