# Outlook

An Outlook account reads and sends through Microsoft Graph, signed in with
your Microsoft account in your browser. It works with Outlook.com and
Hotmail addresses as with Microsoft 365 work or school accounts. Kleia
ships no Microsoft app of its own: you register one, once, in your own
Microsoft Entra admin center, and give its **Client ID** to Kleia. There is
no client secret. This page walks you through it.

Kleia only looks at your mailbox: it never marks a message as read, never
moves or deletes one, and never downloads an attachment to describe it.
Every email it sends asks for your approval first
([Approving actions](validation.md)). Exchange files what you send in its
Sent Items folder itself: Kleia saves no copy.

## Register your app

In the [Microsoft Entra admin center](https://entra.microsoft.com/),
signed in with an account allowed to register applications:

1. **Register the app**: *Identity › Applications › App registrations ›
   New registration*. Give it any name (for example "Kleia").
2. **Choose who can sign in**: under *Supported account types*, choose
   **Accounts in any organizational directory and personal Microsoft
   accounts**. Kleia then signs in with the tenant `common`, which takes
   any work, school or personal account.
3. **Set the redirect address**: under *Redirect URI*, choose the platform
   **Public client/native (mobile & desktop)** and type
   `http://localhost`. In an app already registered: *Authentication › Add
   a platform › Mobile and desktop applications*, custom redirect
   `http://localhost`. Kleia signs in on a port chosen at each sign-in, and
   Microsoft accepts any port for `http://localhost`.
4. **Add the permissions**: *API permissions › Add a permission ›
   Microsoft Graph › Delegated permissions*: `Mail.Read`, `Mail.Send`,
   `offline_access` and `User.Read`. Add `Calendars.ReadWrite` too if you
   want to [turn the calendar on](#turn-the-calendar-on) later, and
   `Contacts.ReadWrite` to [turn the contacts on](#turn-the-contacts-on).
5. **Copy the Client ID**: the *Overview* page shows the **Application
   (client) ID**: keep it for the next step. Create no client secret and
   no certificate: Kleia does not use them.

With a work or school account, your organisation may require an
administrator to consent to these permissions: Microsoft then says that
the app needs an admin's approval. Ask your administrator to grant consent
under *API permissions › Grant admin consent*.

## Add the account in Kleia

In **Settings › Modules › Emails**, under **Accounts**, **Add an account**:

1. Choose the kind **Outlook** and give the account a **Name** (see
   [Email accounts](configuration.md#email-accounts)).
2. Paste the **Client ID** of your app. Leave the **Tenant** at `common`,
   unless your organisation requires its own: then give its domain (for
   example `contoso.onmicrosoft.com`) or its tenant ID.
3. Click **Sign in with Microsoft**. Your browser opens Microsoft's page:
   - Choose your account and sign in.
   - Allow the permissions Kleia asks for: **Read your mail**
     (`Mail.Read`), **Send mail as you** (`Mail.Send`), **Maintain access
     to data you have given it access to** (`offline_access`) and **Sign
     you in and read your profile** (`User.Read`). Without reading, the
     sign-in is refused; without sending, the account reads but cannot
     send, and the connection test says so.
   - The browser then shows a check mark: you can close the tab.
4. The form shows **Signed in as** your address, read-only: it is the one
   Microsoft reports. **Save**.

The account cannot be saved before it is signed in. The sign-in belongs to
the form: closing the form, or changing the client ID or the tenant,
discards it. Nothing is saved before **Save**.

## What Kleia stores

- The configuration file holds the client ID, the tenant when you gave
  one, and the address:

  ```yaml
  modules:
    email:
      accounts:
        office:
          kind: outlook
          config:
            clientId: 00000000-0000-0000-0000-000000000000
            address: alice@contoso.com
  ```

- Microsoft's refresh token is in the system keychain only, under
  `module/email/accounts/office/refreshtoken`. Kleia renews its access by
  itself with it, and keeps the new one Microsoft hands out with every
  renewal.
- **Remove** deletes the account and its token from the keychain.

## Searching

Microsoft Graph gives the 100 matches of a search it finds the most
relevant, and Kleia sorts them newest first. When there were 100 matches or
more, Kleia tells the assistant so: other messages, newer ones included,
may match too.

Microsoft Graph cannot search by read state either. When Kleia searches for
unread messages of an Outlook account, it keeps the unread ones among the
100 most recent matches, and likewise tells the assistant when there were
100 or more: older unread messages may exist.

## Attachments

An Outlook account sends the files you attach in the same single request
to Microsoft Graph as the email itself. Graph takes an email that way only
up to its direct-send limit of about 3 MB for the whole request, and the
files are encoded twice on the way: in practice, **about 1.6 MiB of files**
per email at most, all files together. A larger email is refused before the
approval window opens, with the limit, and nothing is sent: attach smaller
files, or send it from another kind of account (up to 20 MiB). Kleia never
creates an Outlook draft to get around the limit, and never asks for the
permission to change your mailbox.

## Turn the calendar on

The calendar of an Outlook account is off by default: adding the account
gives Kleia your mail only. The calendar signs in with **your own app**,
the one of the account, so the app needs one more permission first:

1. In the [Microsoft Entra admin center](https://entra.microsoft.com/),
   open your app's *API permissions › Add a permission › Microsoft Graph ›
   Delegated permissions* and add **`Calendars.ReadWrite`**. With a work or
   school account, your administrator may have to grant consent again.
2. In Kleia, open **Settings › Calendar** (in the modules of the settings).
   It lists your connected Gmail and Outlook accounts, each with a switch.
3. Turn on the switch of the account. Your browser opens on Microsoft's
   page, already on the address of the account.
4. Sign in with **that** address and allow **Have full access to your
   calendars** (`Calendars.ReadWrite`). Nothing of the mail is asked again.

Kleia keeps a refresh token of its own for the calendar, in your keychain:
the Outlook account and its token are not changed. Without the
`Calendars.ReadWrite` permission on your app, or if you do not allow it,
the calendar is refused ("was not allowed"); signing in with another
Microsoft account is refused too ("came back with another account"). In
both cases nothing is saved and the mail keeps working.

Turning the switch off deletes the calendar's token from your keychain;
the mail stays. Removing the Outlook account does not turn its calendar
off: turn it off first. If you add an account again under the same name
for another address, its old calendar is shown off, "came back with
another account": turning it on signs the new address in and replaces the
old calendar and its token.

## Turn the contacts on

The contacts of an Outlook account are off by default too, and they sign
in with your own app as well:

1. In the [Microsoft Entra admin center](https://entra.microsoft.com/),
   add the delegated permission **`Contacts.ReadWrite`** to your app (*API
   permissions › Add a permission › Microsoft Graph › Delegated
   permissions*). With a work or school account, your administrator may
   have to grant consent again.
2. In Kleia, open **Settings › Contacts** and turn on the switch of the
   account. Your browser opens on Microsoft's page, already on the address
   of the account.
3. Sign in with **that** address and allow **Have full access to your
   contacts** (`Contacts.ReadWrite`). Nothing of the mail nor of the
   calendar is asked again.

Kleia reads the contacts of your default contacts folder and of the
folders under it (the groups), never your organisation's directory. It
keeps a refresh token of its own for the contacts, in your keychain: the
Outlook account, its calendar and their tokens are not changed. Without
the `Contacts.ReadWrite` permission on your app, or with another Microsoft
account, the contacts are refused and nothing is saved. Turning the switch
off deletes the contacts' token; the mail and the calendar stay.

## When the account fails

- **The mail server of "office" refused the credentials**: Microsoft no
  longer accepts the sign-in (you revoked the access, changed your
  password, or your organisation changed its policy). **Edit** the account
  and **Sign in again**.
- **The mail server of "office" does not answer**: Microsoft cannot be
  reached right now; your sign-in is kept, try again later.

## Revoke Kleia's access

- With a personal account: on [account.microsoft.com](https://account.microsoft.com/),
  *Privacy › App access*, remove your app.
- With a work or school account: on
  [myaccount.microsoft.com](https://myaccount.microsoft.com/), *Apps &
  services*, or ask your administrator.
- In either case, deleting the app registration in the Entra admin center
  revokes every sign-in made with it.

Remove the account from Kleia as well: its token is then deleted from your
keychain.
