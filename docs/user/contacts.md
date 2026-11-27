# Contacts

Kleia shows your contacts in a panel of its own, and the assistant can
list, search and read them, and create or change some for you. Every change
it makes asks for your approval first ([Approving actions](validation.md)).

## Your contact sources

The contacts module reads every source you turn on, whatever its kind, in
**Settings › Contacts**:

- **The contacts of a Gmail or Outlook account**: the account is already
  connected for the mail; its contacts are off until you turn them on, with
  a sign-in of their own. See [Gmail](gmail.md#turn-the-contacts-on) and
  [Outlook](outlook.md#turn-the-contacts-on).
- **The contacts app of this computer**: Contacts on a Mac, classic Outlook
  on Windows, read-only. See [Contacts and classic Outlook
  contacts](contacts-app.md).
- **Other sources you add yourself**: [a CardDAV server or a vCard (.vcf)
  file](carddav-vcf.md).

The page has two parts:

- **Contact sources** lists every source, whatever its kind, with its name,
  its kind, its address and, when it fails, the reason. **Add an account**
  adds the ones you set up yourself: choose the kind and fill in the form.
  **Remove** deletes a source, after a confirmation that names it; the
  contacts stay where they are.
- **Contacts of the connected accounts** has a switch for the contacts of
  each Gmail or Outlook account. Turning it off deletes the contacts'
  sign-in; the mail keeps working.

## The Contacts panel

**Contacts**, in the sidebar, opens your contacts in the side panel: the
contacts of every source turned on, sorted by name. Each shows its name,
its organization, its first email address and the source it comes from.

- **Search the contacts** narrows the list as you type: a name, an email
  address, an organization or a phone number (its digits are enough).
  Accents and case do not matter.
- **Account**, when several sources are on, keeps the contacts of one
  source.
- **Group** keeps the contacts of one group (a Google label, an Outlook
  contact folder, a group of the Contacts app).

At most 200 contacts are listed at once; when there are more, the panel
says so: search to narrow them. The list is loaded when you open the panel;
**Refresh** loads it again.

Click a contact to open its card: its email addresses and phone numbers,
each with its label (home, work, mobile, other), its postal addresses, its
organization and job title, its birthday, its websites, its groups and its
source. Clicking an email address opens your mail app; clicking a phone
number opens the app your system uses for calls. **Back to the contacts**
returns to the list as you left it.

The panel only shows: it changes nothing, and a contact's notes are never
shown in it. To create or change a contact, ask the assistant in a
conversation. Showing a contact in the panel never brings it into a
conversation.

A contact is untrusted content: its fields are shown as plain text, on one
line each.

When a source does not answer, a banner names it with the reason, and the
contacts of the other sources are listed. Without any source turned on, the
panel says so and offers an **Open Settings › Contacts** button.
