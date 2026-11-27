# CardDAV and .vcf contacts

Besides the contacts of your Gmail and Outlook accounts, the contacts
module reads two sources you add yourself, in **Settings › Contacts ›
Add an account**:

- a **CardDAV server** (iCloud, Fastmail, Nextcloud, Radicale, Baïkal…):
  Kleia reads its contacts, and creates or updates them;
- a **vCard file (.vcf)** on your computer, or a folder of them: Kleia
  only reads it.

Every change Kleia makes to a contact asks for your approval first
([Approving actions](validation.md)), and never overwrites a contact
changed elsewhere since Kleia read it.

## A CardDAV server

1. In **Settings › Contacts**, click **Add an account**, give it a name
   and choose **CardDAV server**.
2. Type the **server address**. It must start with `https://`: Kleia never
   sends your password over an unencrypted connection, and refuses an
   `http://` address ("must be reached over HTTPS"). The server's address
   is enough: Kleia finds your address books itself.
3. Type your **username** and your **password**.
4. Click **Connect to the server**. Kleia lists the address books you can
   write to: pick the **address book** of this account. Kleia reads its
   contacts, and creates a new contact there. To read another address book
   of the same server, add another account.
5. Click **Save**. The password is kept in your system keychain, never in
   `config.yaml`.

**Test the connection** checks the address, the password and that the
server has address books, without saving anything.

### iCloud

- Server address: `https://contacts.icloud.com`
- Username: the email address of your Apple Account.
- Password: an **app-specific password**, not your Apple Account
  password. Make one at [account.apple.com](https://account.apple.com),
  in **Sign-In and Security › App-Specific Passwords**, name it "Kleia",
  and paste it. Two-factor authentication must be on.

### Fastmail

- Server address: `https://carddav.fastmail.com`
- Username: your full Fastmail address.
- Password: an app password made in **Settings › Privacy & Security ›
  Manage app passwords**, with access to contacts (CardDAV).

### Nextcloud

- Server address: `https://cloud.example.com/remote.php/dav` (your
  server's address, followed by `/remote.php/dav`).
- Username: your Nextcloud username.
- Password: an app password made in **Personal settings › Security ›
  Devices & sessions**.

## A .vcf file or folder

1. In **Settings › Contacts**, click **Add an account**, give it a name
   and choose **vCard file (.vcf)**.
2. Type the path of a `.vcf` file, or of a folder: Kleia then reads every
   `.vcf` file in it, not those of its subfolders.
3. Click **Save**.

The file or folder must be in one of your **allowed folders**
(**Settings › Allowed folders**): another path is refused when you save
("is not in an allowed folder"), and so is a folder you no longer allow,
the next time Kleia reads it.

Kleia reads the files again each time it looks at the contacts: a file
you edit, or that another app exports again, is seen at once. Such
contacts are read-only: Kleia never changes the files. A card Kleia
cannot read is skipped; the others are read.

## Groups

A contact's groups are its **categories** (the `CATEGORIES` of its vCard)
and, on iCloud or a Mac, the **groups** of the address book that list it.
You can ask Kleia for the contacts of a group by its name.
