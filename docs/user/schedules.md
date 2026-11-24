# Schedules

A schedule makes Kleia remind you of something at a given time, once or on
a repeating rhythm. When a reminder comes due, Kleia sends a notification;
the notification never shows your text, only that a reminder is due. Click
it to open the schedules panel on that reminder.

## The schedules panel

Click **Schedules** in the sidebar, next to **Tasks**, to open your
schedules in the side panel. It shows one list:

- first the **Missed** reminders and the **Delivered** ones, the oldest
  first;
- then the upcoming ones, the soonest first.

Each line shows its text, its date and time, and the actions its state
allows:

- an upcoming schedule can be cancelled with **Cancel**;
- a missed one can be run now with **Run**, put aside with **Dismiss**, or
  cancelled with **Cancel**;
- a delivered reminder stays in the list, with its text, until you click
  **Dismiss**.

What you do in the panel applies at once, without the assistant and without
confirmation: there is no undo. A schedule the assistant created from a
conversation carries the tag **Agent** and a link, **Open conversation**.

## Adding a reminder

At the top of the panel, type what to remind you of, then choose:

- **Once**: pick a date and a time. The time is your computer's local time.
  A time already past is refused, and so is a time your clocks skip when
  they move forward for daylight saving time.
- **Repeat**: type a cron expression of exactly five fields, in your
  computer's local time: minute, hour, day of the month, month, day of the
  week. For example, `0 9 * * 1` reminds you every Monday at 09:00, and
  `*/30 9-17 * * 1-5` every half hour from 09:00 to 17:30 on weekdays.
  Shortcuts such as `@daily` and time zone prefixes are refused.

Then click **Add the reminder**. The panel only creates reminders: a
scheduled task for the assistant is created from a conversation, by asking
the assistant.

## Asking the assistant

In a conversation, you can also ask the assistant to schedule something:
"remind me tomorrow at 9 to call the bank", or "every Monday at 09:00,
summarise my inbox". It creates either a reminder, delivered as above, or a
scheduled task: at that time, the assistant receives your text again as a
message in that same conversation. A scheduled task cannot be created in an
incognito conversation.

The assistant always asks you before it creates a schedule, every time:
there is no "for this session" choice. Its request shows the kind, the text
and the local time or the cron expression it chose.

## Missed schedules

Kleia delivers a reminder only while it is running. A reminder that came
due while Kleia was closed, or while your computer was asleep for more than
a minute, is **Missed**: it is not delivered late on its own, and Kleia
tells you once that schedules were missed. From the panel:

- **Run** delivers it now; a repeating one then waits for its next time;
- **Dismiss** puts it aside: a one-time reminder is deleted, a repeating one
  waits for its next time.

## When a scheduled task runs

At its time, a scheduled task sends its text in its conversation as if you
had typed it: the same model, the same tools, the same confirmations. An
action that needs your approval asks in the usual dialog; if you quit Kleia
while it waits, the dialog is gone and the action is not replayed. If the
conversation is busy with another answer, the task waits one more minute;
cancelling its schedule meanwhile stops it, but a task already running is
not stopped by a cancel.
When the answer ends, Kleia tells you that the task finished, or that it
failed; clicking the notification opens the conversation. Stopping the
answer yourself tells nothing. Deleting a conversation cancels its scheduled
tasks.

## Notifications

Reminders are notifications from the source **Schedules**. In the settings,
under notifications, turning off **Schedules** silences your reminders:
they are no longer shown at all, neither in the notification centre nor as
system notifications.

A permission granted for this session also applies to scheduled tasks in
that conversation, until you quit Kleia.
