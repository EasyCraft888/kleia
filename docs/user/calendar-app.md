# Calendar and classic Outlook calendars

On a Mac, Kleia can use the events of the Calendar app; on Windows, those
of an account of classic Outlook. Kleia reads and changes them through the
app itself, with its automation interface: whatever the app shows (iCloud,
Google, Exchange or any other calendar set up in it), Kleia reaches
through it, with no password or sign-in of its own.

The kind **Calendar (Mac)** is offered only on a Mac where Calendar is
installed, and **Outlook calendar (classic, Windows)** only on Windows
where classic Outlook is installed. Finding that out asks the app
nothing. The new Outlook for Windows and Outlook for Mac are never
offered.

## Add the account in Kleia

In **Settings › Modules › Calendar**, under **Calendar sources**, **Add an
account**:

1. Choose the kind and give the account a **Name**. There is nothing to
   type.
2. Click **Connect to Calendar** (or **Connect to Outlook**). The app
   opens if it was closed and, the first time, macOS asks whether Kleia
   may control Calendar: click **Allow**. Outlook may show its warning
   that a program is trying to access it: choose **Allow**.
3. Calendar is one account, with every calendar the app shows. Outlook
   lists its accounts with their addresses: pick the one this Kleia
   account stands for. **Save**.

There is no secret: nothing goes to the system keychain. The configuration
file holds the app's name (Calendar), or the StoreID of the Outlook
account and its address.

## What Kleia can change

Kleia creates, changes and deletes events through the app; every change
asks for your approval first ([Approving actions](validation.md)). It
never sends an invitation: an event with attendees is refused.

- With **Calendar**, a recurring event is changed or deleted as a whole
  series. Calendar does not let another app change one occurrence alone:
  Kleia refuses it, saying the calendar cannot be changed. Make that change
  in Calendar itself.
- With **classic Outlook**, one occurrence can be changed or deleted
  alone: Outlook keeps it as an exception of its series.
- A calendar you may only read (a subscribed or shared one) cannot be
  changed.

Calendar does not tell whether an event shows you as busy or free: Kleia
says it does not know.

## When the account fails

- **Kleia was not allowed to control the calendar app**: on a Mac, allow
  it again in **System Settings › Privacy & Security › Automation**: under
  Kleia, turn on **Calendar**. With classic Outlook, choose **Allow** in
  Outlook's warning when Kleia tries again.
- **The calendar app is not available on this computer**: the app is not
  installed here, or cannot be opened. With classic Outlook, Outlook and
  Kleia must run at the same elevation level.
- **The calendar app no longer holds the account**: the account was
  removed from Outlook, or Calendar shows no calendar. **Edit** the Kleia
  account and connect again, or remove it.
