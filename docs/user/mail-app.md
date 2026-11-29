# Apple Mail and classic Outlook

On a Mac, an email account can be one of the accounts of Apple Mail, the
mail app of macOS. Kleia then reads and sends through Mail itself, with
its automation interface: whatever Mail can reach (iCloud, an Exchange or
Google account set up in Mail, any other), Kleia reaches through it, with
no password or sign-in of its own. The same tools, the same Emails panel
and the same approval window work on it as on your other accounts.

The kind **Apple Mail** is offered only on a Mac where Mail is installed.
Finding that out asks Mail nothing.

Kleia only looks at your mailbox: it never marks a message as read, never
moves or deletes one, and never saves an attachment to describe it. Every
email it sends asks for your approval first
([Approving actions](validation.md)). Mail files what it sends in its own
Sent mailbox: Kleia saves no copy.

## Add the account in Kleia

In **Settings › Modules › Emails**, under **Accounts**, **Add an account**:

1. Choose the kind **Apple Mail** and give the account a **Name** (see
   [Email accounts](configuration.md#email-accounts)). There is nothing to
   type: next to the button, the form says that Mail will open and that
   macOS will ask whether Kleia may control it.
2. Click **Connect to Mail**. Mail opens if it was closed and, the first
   time, macOS asks whether Kleia may control Mail: click **Allow** (on
   some versions, **OK**).
3. The form lists the accounts of Mail with their addresses: pick the one
   this Kleia account stands for. **Save**.

One Kleia account is one Mail account: to use several, add one Kleia
account for each. Nothing is saved before **Save**.

## What Kleia stores

- The configuration file holds the id Mail gives the account, never its
  name, and its address:

  ```yaml
  modules:
    email:
      accounts:
        mac:
          kind: apple_mail
          config:
            appAccount: 5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10
            address: alice@icloud.com
  ```

- There is no secret: nothing goes to the system keychain. Mail keeps the
  passwords of its accounts itself.
- **Remove** deletes the Kleia account; the Mail account is untouched.

## Searching

A search of an Apple Mail account looks at the 500 most recent messages
of the mailbox. When the mailbox holds more, Kleia tells the assistant so:
older messages may match too.

## Replying

A reply goes through Mail's own reply, without opening a window, to the
original found among the 500 most recent messages of the inbox. When the
original is no longer there (you deleted or moved it in Mail before
approving the reply), nothing is sent and the assistant is told the email
was refused.

Mail does not tell Kleia the Message-ID it gives what it sends: the
assistant is told the email was sent, without its Message-ID.

## Attachments

Apple Mail and classic Outlook send the files you attach, up to 20 MiB
once encoded, as any account. Kleia never gives the mail app your own
file: once you approved the email, it writes a private copy of the bytes it
checked into a folder of its own, readable by you only, inside Kleia's data
folder, and the app attaches that copy. Each copy keeps its file's name:
two files of the same name (even differing only in case) cannot go in one
email, and such an email is refused before the approval window opens.

- Classic Outlook copies the file into the message as it sends it: the
  copy is deleted as soon as Outlook is done.
- Apple Mail may read the file a little later, while the message waits in
  its outbox: the copy stays up to an hour, then Kleia deletes it (at the
  next email with attachments, or the next time Kleia starts). When the
  email was refused before Mail sent it, the copy is deleted at once.

Once Mail has queued the message, Kleia is told it was sent. If Mail's
server refuses it afterwards (a size limit of the provider, for example),
Kleia does not see it: Mail shows the failure in its outbox.

## When the account fails

- **Kleia was not allowed to control the mail app**: on a Mac, you
  refused the permission, or withdrew it. Allow it again in **System Settings ›
  Privacy & Security › Automation**: under Kleia, turn on **Mail**. Then
  try again.
- **The mail app is not available on this computer**: Mail is not
  installed here, or cannot be opened. The account is still listed in the
  settings, and works again where Mail is. With classic Outlook, the usual
  cause is that Outlook and Kleia run at different elevation levels, one
  of them as administrator: run both the same way.
- **The mail app no longer holds the account**: the account was removed
  from Mail. **Edit** the Kleia account, **Connect to Mail** again and
  pick the account, or remove it. Your other accounts still answer.

Messages are known to Kleia by Mail's own ids: a message you move to
another mailbox in Mail may no longer open from an earlier list.

## Classic Outlook on Windows

On Windows, an email account can likewise be one of the accounts of
classic Outlook, the desktop app of Microsoft 365 and Office. Kleia then
reads and sends through Outlook itself, with its automation interface:
whatever Outlook can reach (Exchange, Outlook.com, an IMAP account set up
in Outlook), Kleia reaches through it, with no password or sign-in of its
own. Everything said above about Apple Mail holds for it, unless said
otherwise here.

The kind **Outlook (classic, Windows)** is offered only on Windows where
classic Outlook is installed. The new Outlook for Windows and Outlook for
Mac cannot be controlled by another app: they are never offered. Finding
that out asks Outlook nothing.

### Outlook's programmatic-access warning

When a program other than Outlook reads addresses or sends through it,
Outlook may show a warning that *a program is trying to access e-mail
address information* or *to send e-mail on your behalf*, and ask whether
to allow it. It does so when it considers your antivirus out of date, or
when your organisation requires it. Kleia says so next to the
**Connect to Outlook** button.

- Choose **Allow** (you may allow access for up to 10 minutes) so that
  Kleia can read and send. Choose **Deny** and the account fails with
  **Kleia was not allowed to control the mail app**: your other accounts
  still answer. Try again and choose **Allow**.
- When the warning comes back too often, bring your antivirus up to date:
  Outlook no longer warns when it finds one up to date. Its settings are
  in Outlook under **File › Options › Trust Center › Trust Center
  Settings › Programmatic Access**, often set by your organisation.

The warning is not only shown on **Connect to Outlook**: it can also
appear later, when Kleia refreshes the inbox or sends.

On a computer managed by your organisation, Kleia's bridge to Outlook may
be blocked altogether: a Group Policy that sets PowerShell's execution
policy, or PowerShell's Constrained Language Mode, stops its scripts. The
account then fails with a script failure rather than one of the reasons
above; ask your administrator.

### Add the account in Kleia

In **Settings › Modules › Emails**, under **Accounts**, **Add an account**:

1. Choose the kind **Outlook (classic, Windows)** and give the account a
   **Name**. There is nothing to type.
2. Click **Connect to Outlook**. Outlook starts if it was closed; answer
   **Allow** if it shows its warning.
3. The form lists the accounts of Outlook with their addresses: pick the
   one this Kleia account stands for. **Save**.

The configuration file holds the StoreID of the account's mailbox in
Outlook, never its name, and its address; there is no secret:

```yaml
modules:
  email:
    accounts:
      pc:
        kind: outlook_classic
        config:
          appAccount: 0000000038A1BB1005E5101AA1BB08002B2A56C2
          address: alice@corp.example
```

If you recreate your Outlook profile, the StoreID may change: **Edit** the
Kleia account, **Connect to Outlook** again and pick the account.

### Searching and replying with classic Outlook

A search looks at the 500 most recent messages of the inbox (or of the
folder named). When the folder holds more, Kleia tells the assistant so:
older messages may match too.

A reply goes through Outlook's own **Reply**, to the original found by its
Message-ID among the 500 most recent messages of the inbox. When the
original is no longer there (you deleted it, or moved it out of the inbox,
before approving the reply), nothing is sent and the assistant is told the
email was refused. Outlook files what it sends in its Sent Items and does
not tell Kleia the Message-ID it gave.

Messages are known to Kleia by Outlook's own ids: a message you move to
another store may no longer open from an earlier list.
