# Skills

A skill is a set of instructions you give Kleia for one kind of task: your
weekly review, the way you write emails, the format of your meeting notes.
You write it once; the assistant follows it each time a request matches.

## How the assistant uses a skill

At each message, the assistant sees the name and the description of every
enabled skill, nothing more. When your request matches a description, it
reads the instructions of that skill, then does the task. The description
is what it decides on: say what the skill does and when to use it.

A skill only gives instructions. It never gives the assistant more rights:
your permissions still apply, and the actions you validate still ask you.

## Use a skill on purpose

You can choose the skill yourself instead of waiting for the assistant to
pick it. Type `/` at the start of the message: the enabled skills are
listed, filtered as you type. Choose one with the arrow keys and
**Enter** (or a click): it shows as a chip above your message. Write the
message and send it: the skill is read before the assistant answers, and
the conversation shows which skill was used. A `/word` that is not one of
your enabled skills is sent as ordinary text.

## See your skills

Open **Settings › Skills**. Each skill shows its name, its description and
its origin: **Created** for a skill written in Kleia, or **Imported from**
a file, with the date of the import. A skill that lists the tools it
expects shows them; that list grants no permission.

With no skill yet, the section says so and explains what a skill is.

## Create and edit a skill

In **Settings › Skills**, **Create a skill** opens a form:

- **Name**: lowercase letters, digits and hyphens, such as
  `weekly-review`. It is also the name of the skill's folder.
- **Description**: what the skill does and when to use it, in one or two
  sentences. The assistant decides from it alone whether a request needs
  the skill.
- **Version**, if you want to number your changes.
- **Instructions**: what the assistant should do, in Markdown, on as many
  lines as you need.
- **Resource files**: text files the instructions refer to, such as a
  template or a list (`.md`, `.txt`, `.json`, `.yaml`, `.yml`, `.csv`,
  `.tsv`). The assistant reads one only when it needs it.

A skill you create is enabled at once and used from your next message.
The pencil of a skill opens the same form to edit it; renaming it renames
its folder. When Kleia refuses a skill (a name already taken, a missing
description, instructions too long), the reason shows under the field.

## Import a skill

**Import a skill** opens your system's file picker: choose a skill's folder
(the one holding `SKILL.md`) or a zip archive (`.zip`, `.skill`). Skills
written for Claude in the Agent Skills format work as they are, as long as
they hold only text: a skill that ships scripts or binaries is refused.

Before anything is added, Kleia shows the skill: its name, version and
description, its instructions in full and the list of its files. Read the
instructions: they are what the assistant will follow. **Import** adds the
skill, **disabled**; nothing is written if you cancel. An invalid or too
large skill is refused with the reason, and nothing is written.

An imported skill shows where it came from and when. It stays external
content even once you enable it: in a conversation where the assistant
uses it, every action that changes something asks you first, whatever the
skill says. To trust a skill fully, create your own with its text.

## Enable, disable and delete

The switch of a skill enables or disables it, from your next message: a
disabled skill is never offered to the assistant. **Delete** removes the
skill for good, after a confirmation.

## Skills and the size of the conversation

The list of your enabled skills, and every skill the assistant reads, take
room in what the model can hold at once. Under an answer, the usage line
shows their estimated share, for example `~310 skill tokens`: a long skill
makes every following message of the conversation a little more
expensive. A skill too large for the room left is not read at all, and
the assistant is told why; start a new conversation, or shorten the skill
and move its details to resource files.

## Where skills are kept

Skills are kept on this computer, one folder per skill in the `skills`
folder of Kleia's data folder, with a `SKILL.md` file. You can read and
edit them by hand; Kleia sees your changes at the next message. A skill
folder copied there by hand counts as imported and starts disabled.

The instructions of a skill the assistant reads are sent to the model with
the rest of the conversation: with a remote provider, they leave your
machine like your messages do.
