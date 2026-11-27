# Gmail

A Gmail account reads and sends through the Gmail API, signed in with your
Google account in your browser. There is nothing to set up beforehand:
Kleia signs you in with its own Google client.

Kleia only looks at your mailbox: it never marks a message as read, never
labels, moves or deletes one, and never downloads an attachment to describe
it. Every email it sends asks for your approval first
([Approving actions](validation.md)). Gmail files what you send in its Sent
folder itself: Kleia saves no copy.

## Add the account

In **Settings › Modules › Emails**, under **Accounts**, **Add an account**:

1. Choose the kind **Gmail** and give the account a **Name** (see
   [Email accounts](configuration.md#email-accounts)).
2. Click **Sign in with Google**. Your browser opens Google's page:
   - choose the Google account whose mail Kleia will read;
   - if Google warns that it **hasn't verified this app**, click
     **Advanced**, then **Go to Kleia**;
   - allow both permissions Kleia asks for: `gmail.readonly`, which Google
     shows as **View your email messages and settings**, and `gmail.send`,
     shown as **Send email on your behalf**. Without reading, the sign-in
     is refused; without sending, the account reads but cannot send, and
     the connection test says so;
   - the browser then shows a check mark: you can close the tab.
3. The form shows **Signed in as** your Gmail address, read-only: it is the
   one Google reports. **Save**.

The account cannot be saved before it is signed in. The sign-in belongs to
the form: closing the form discards it. Nothing is saved before **Save**.

## What Kleia stores

- The configuration file holds the address only:

  ```yaml
  modules:
    email:
      accounts:
        perso:
          kind: gmail
          config:
            address: alice@gmail.com
  ```

- Google's refresh token is in the system keychain only, under
  `module/email/accounts/perso/refreshtoken`. Kleia renews its access by itself with the refresh token, and keeps the new one
  when Google replaces it.
- **Remove** deletes the account and its token from the keychain.

## Turn the calendar on

The calendar of a Gmail account is off by default: adding the account
gives Kleia your mail only. To let Kleia read and change your Google
Calendar too:

1. Open **Settings › Calendar** (in the modules of the settings). It lists
   your connected Gmail and Outlook accounts, each with a switch.
2. Turn on the switch of the account. Your browser opens on Google's page,
   already on the address of the account.
3. Sign in with **that** address and allow the calendar: Kleia asks only
   to **view and edit events on all your calendars** and to **see the list
   of your calendars**. Nothing of the mail is asked again.

Kleia keeps a refresh token of its own for the calendar, in your keychain:
the Gmail account and its token are not changed. Signing in with another
Google account is refused ("came back with another account"), and so is a
sign-in that does not allow the calendar ("was not allowed"); in both
cases nothing is saved and the mail keeps working.

Turning the switch off deletes the calendar's token from your keychain;
the mail stays. Removing the Gmail account does not turn its calendar off:
turn it off first. If you add an account again under the same name for
another address, its old calendar is shown off, "came back with another
account": turning it on signs the new address in and replaces the old
calendar and its token.

## Turn the contacts on

The contacts of a Gmail account are off by default too. To let Kleia read
your Google contacts and add or change some:

1. Open **Settings › Contacts** (in the modules of the settings). It lists
   your connected Gmail and Outlook accounts, each with a switch.
2. Turn on the switch of the account. Your browser opens on Google's page,
   already on the address of the account.
3. Sign in with **that** address and allow the contacts: Kleia asks only to
   **see, edit, download and permanently delete your contacts** and to
   **see your primary Google Account email address** (to check that you
   signed in with the right account). Nothing of the mail nor of the
   calendar is asked again.

Kleia reads your **My contacts** and their labels (the groups), never your
"Other contacts" nor your organisation's directory. It keeps a refresh
token of its own for the contacts, in your keychain: the Gmail account,
its calendar and their tokens are not changed. Another Google account, or
a sign-in that does not allow the contacts, is refused as for the
calendar, and nothing is saved. Turning the switch off deletes the
contacts' token; the mail and the calendar stay.

## When the account fails

- **The mail server of "perso" refused the credentials**: Google no longer
  accepts the sign-in (you revoked the access or changed your password).
  **Edit** the account and **Sign in again**.
- **The mail server of "perso" does not answer**: Google cannot be reached
  right now; your sign-in is kept, try again later.

## Revoke Kleia's access

In your Google account, *Security › Your connections to third-party apps &
services*, choose Kleia, then **Delete all connections**.
Remove the account from Kleia as well: its tokens are then deleted from your
keychain.
