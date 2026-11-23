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
the form: closing the form, or changing the client ID, discards it. Nothing
is saved before **Save**.

## Use a Google client of your own (optional)

Leave **Client ID** and **Client secret** empty unless you want Kleia to
reach Gmail through a client you own, for instance in an organization that
only allows its own apps. In the
[Google Cloud console](https://console.cloud.google.com/):

1. **Create a project** (any name), and select it.
2. **Enable the Gmail API**: *APIs & Services › Library*, search for
   "Gmail API", then **Enable**.
3. **Set up the consent screen**: *Google Auth Platform › Branding*. Choose
   the **External** audience (or **Internal** in a Google Workspace
   organization), give an app name and your own address as the support and
   developer contact.
4. **Publish the app**: under *Audience*, set the publishing status to
   **In production**. Left in **Testing**, Google signs you out every 7
   days.
5. **Create the client**: *Google Auth Platform › Clients › Create client*,
   application type **Desktop app**. Keep its **Client ID** and **Client
   secret**: Google shows the secret only once.

You do not register a redirect address: a Desktop app client accepts
Kleia's, `http://127.0.0.1` on a port chosen at each sign-in. Paste both
values in the account's form **before** you click **Sign in with Google**.
An account moved from Kleia's client to your own, or back, signs in again.

## What Kleia stores

- The configuration file holds the address, and the client ID when you
  use a client of your own:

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
  `module/email/accounts/perso/refreshtoken`; with a client of your own,
  its secret too, under `module/email/accounts/perso/clientsecret`. Kleia
  renews its access by itself with the refresh token, and keeps the new one
  when Google replaces it.
- **Remove** deletes the account and its secrets from the keychain.

## When the account fails

- **The mail server of "perso" refused the credentials**: Google no longer
  accepts the sign-in (you revoked the access, changed your password, or
  your own client's app is still in **Testing**). **Edit** the account and
  **Sign in again**.
- **The mail server of "perso" does not answer**: Google cannot be reached
  right now; your sign-in is kept, try again later.

## Revoke Kleia's access

In your Google account, *Security › Your connections to third-party apps &
services*, choose Kleia (or your own app), then **Delete all connections**.
Remove the account from Kleia as well: its tokens are then deleted from your
keychain.
