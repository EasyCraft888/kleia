# Gmail

A Gmail account reads and sends through the Gmail API, signed in with your
Google account in your browser. Kleia ships no Google client of its own: you
create one, once, in your own Google Cloud console, and give its **Client
ID** and **Client secret** to Kleia. This page walks you through it.

Kleia only looks at your mailbox: it never marks a message as read, never
labels, moves or deletes one, and never downloads an attachment to describe
it. Every email it sends asks for your approval first
([Approving actions](validation.md)). Gmail files what you send in its Sent
folder itself: Kleia saves no copy.

## Create your Google client

In the [Google Cloud console](https://console.cloud.google.com/), signed in
with the Google account whose mail Kleia will read:

1. **Create a project** (any name, for example "Kleia"), and select it.
2. **Enable the Gmail API**: *APIs & Services › Library*, search for
   "Gmail API", then **Enable**.
3. **Set up the consent screen**: *APIs & Services › OAuth consent screen*
   (or *Google Auth Platform › Branding*). Choose the **External** audience,
   give an app name and your own address as the support and developer
   contact.
4. **Publish the app**: under *Audience*, set the publishing status to
   **In production**. You do not need Google's verification for your own
   use. Left in **Testing**, Google signs you out every 7 days.
5. **Create the client**: *APIs & Services › Credentials › Create
   credentials › OAuth client ID*, application type **Desktop app**. Google
   shows its **Client ID** and **Client secret**: keep them for the next
   step.

You do not register a redirect address: a Desktop app client accepts
Kleia's, `http://127.0.0.1` on a port chosen at each sign-in.

## Add the account in Kleia

In **Settings › Modules › Emails**, under **Accounts**, **Add an account**:

1. Choose the kind **Gmail** and give the account a **Name** (see
   [Email accounts](configuration.md#email-accounts)).
2. Paste the **Client ID** and the **Client secret** of your Google client.
3. Click **Sign in with Google**. Your browser opens Google's page:
   - Google warns that it **hasn't verified this app**: it is your own
     client. Click **Advanced**, then **Go to** your app's name.
   - Allow both permissions Kleia asks for: `gmail.readonly`, which Google
     shows as **View your email messages and settings**, and `gmail.send`,
     shown as **Send email on your behalf**. Without reading, the sign-in
     is refused; without sending, the account reads but cannot send, and
     the connection test says so.
   - The browser then shows a check mark: you can close the tab.
4. The form shows **Signed in as** your Gmail address, read-only: it is the
   one Google reports. **Save**.

The account cannot be saved before it is signed in. The sign-in belongs to
the form: closing the form, or changing the client ID, discards it. Nothing
is saved before **Save**.

## What Kleia stores

- The configuration file holds the client ID and the address:

  ```yaml
  modules:
    email:
      accounts:
        perso:
          kind: gmail
          config:
            clientId: 1234-abcd.apps.googleusercontent.com
            address: alice@gmail.com
  ```

- The client secret and Google's refresh token are in the system keychain
  only, under `module/email/accounts/perso/clientsecret` and
  `module/email/accounts/perso/refreshtoken`. Kleia renews its access by
  itself with the refresh token, and keeps the new one when Google replaces
  it.
- **Remove** deletes the account and both secrets from the keychain.

## When the account fails

- **The mail server of "perso" refused the credentials**: Google no longer
  accepts the sign-in (you revoked the access, changed your password, or the
  app is still in **Testing**). **Edit** the account and **Sign in again**.
- **The mail server of "perso" does not answer**: Google cannot be reached
  right now; your sign-in is kept, try again later.

## Revoke Kleia's access

In your Google account, *Security › Your connections to third-party apps &
services*, choose your app, then **Delete all connections**. Remove the
account from Kleia as well: its tokens are then deleted from your keychain.
