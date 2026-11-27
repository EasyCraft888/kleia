# CalDAV and .ics calendars

Besides the calendars of your Gmail and Outlook accounts, the calendar
module reads two sources you add yourself, in **Settings › Calendar ›
Add an account**:

- a **CalDAV server** (Fastmail, iCloud, Nextcloud, Radicale, Baïkal…):
  Kleia reads and writes its events;
- an **iCalendar file (.ics)** on your computer, or a folder of them:
  Kleia only reads it.

Every change Kleia makes to an event asks for your approval first
([Approving actions](validation.md)), and never overwrites an event changed
elsewhere since Kleia read it.

## A CalDAV server

1. In **Settings › Calendar**, click **Add an account**, give it a name and
   choose **CalDAV server**.
2. Type the **server address**. It must start with `https://`: Kleia never
   sends your password over an unencrypted connection, and refuses an
   `http://` address ("must be reached over HTTPS"). The server's address
   is enough (for example `https://caldav.fastmail.com`): Kleia finds your
   calendars itself. It sends your password only to the host you typed or
   one of its subdomains: if the server points elsewhere, Kleia stops ("No
   CalDAV calendar was found") and you type the full address of your
   calendars, as your provider shows it.
3. Type your **username** and your **password**. With iCloud or Fastmail,
   use an app-specific password made for Kleia in your account's security
   settings.
4. Click **Connect to the server**. Kleia lists the calendars you can
   write to: pick the **default calendar**, where a new event goes when
   none is named.
5. Click **Save**. The password is kept in your system keychain, never in
   `config.yaml`.

**Test the connection** checks the address, the password and that the
server has calendars, without saving anything.

## An .ics file or folder

1. In **Settings › Calendar**, click **Add an account**, give it a name and
   choose **iCalendar file (.ics)**.
2. Type the path of an `.ics` file, or of a folder: Kleia then reads every
   `.ics` file in it, not those of its subfolders.
3. Click **Save**.

The file or folder must be in one of your **allowed folders**
(**Settings › Allowed folders**): another path is refused when you save
("is not in an allowed folder"), and so is a folder you no longer allow,
the next time Kleia reads it.

Kleia reads the files again each time it looks at the calendar: a file
you edit, or that another app exports again, is seen at once. Such a
calendar is read-only: Kleia never changes the files. A `webcal:`
subscription is not supported: export the calendar to an `.ics` file
instead.
