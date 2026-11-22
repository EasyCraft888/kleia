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
   `offline_access` and `User.Read`.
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
