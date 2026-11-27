# Contacts and classic Outlook contacts

On a Mac, Kleia can read the contacts of the Contacts app; on Windows,
those of an account of classic Outlook. Kleia reads them through the app
itself, with its automation interface: whatever the app shows (iCloud,
Google, Exchange or any other account set up in it), Kleia reaches
through it, with no password or sign-in of its own.

The kind **Contacts (Mac)** is offered only on a Mac where Contacts is
installed, and **Outlook contacts (classic, Windows)** only on Windows
where classic Outlook is installed. Finding that out asks the app
nothing. The new Outlook for Windows and Outlook for Mac are never
offered.

## Add the account in Kleia

In **Settings › Modules › Contacts**, under **Contact sources**, **Add an
account**:

1. Choose the kind and give the account a **Name**. There is nothing to
   type.
2. Click **Connect to Contacts** (or **Connect to Outlook**). The app
   opens if it was closed and, the first time, macOS asks whether Kleia
   may control Contacts: click **Allow**. macOS may also ask whether
   Kleia may access your contacts: click **Allow** too. Outlook may show
   its warning that a program is trying to access it: choose **Allow**.
3. Contacts is one account, with every contact the app shows. Outlook
   lists its accounts with their addresses: pick the one this Kleia
   account stands for. **Save**.

There is no secret: nothing goes to the system keychain. The configuration
file holds the app's name (Contacts), or the StoreID of the Outlook
account and its address.

## What Kleia reads

Kleia reads the names, organization and job title, email addresses, phone
numbers, postal addresses, birthday, web addresses and notes of each
contact, at most 5,000 contacts per account.

- With **Contacts**, the groups are the groups of the app; a contact can
  be in several.
- With **classic Outlook**, the groups are the contact folders under the
  **Contacts** folder of the account; a contact of the **Contacts** folder
  itself is in no group.

These contacts are **read-only**: Kleia cannot create or change them.
Change them in the app itself.

## When the account fails

- **Kleia was not allowed to control the contacts app**: on a Mac, allow
  it again in **System Settings › Privacy & Security › Automation**: under
  Kleia, turn on **Contacts**. Check Kleia in **System Settings › Privacy &
  Security › Contacts** too. With classic Outlook, choose **Allow** in
  Outlook's warning when Kleia tries again.
- **The contacts app is not available on this computer**: the app is not
  installed here, or cannot be opened. With classic Outlook, Outlook and
  Kleia must run at the same elevation level.
- **The contacts app no longer holds the account**: the account was
  removed from Outlook. **Edit** the Kleia account and connect again, or
  remove it.
