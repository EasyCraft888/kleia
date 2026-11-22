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

## See your skills

Open **Settings › Skills**. Each skill shows its name, its description and
its origin: **Created** for a skill written in Kleia, or **Imported from**
a file, with the date of the import. A skill that lists the tools it
expects shows them; that list grants no permission.

With no skill yet, the section says so and explains what a skill is.

## Enable, disable and delete

The switch of a skill enables or disables it, from your next message: a
disabled skill is never offered to the assistant. **Delete** removes the
skill for good, after a confirmation.

## Where skills are kept

Skills are kept on this computer, one folder per skill in the `skills`
folder of Kleia's data folder, with a `SKILL.md` file. You can read and
edit them by hand; Kleia sees your changes at the next message. A skill
folder copied there by hand counts as imported and starts disabled.

The instructions of a skill the assistant reads are sent to the model with
the rest of the conversation: with a remote provider, they leave your
machine like your messages do.
