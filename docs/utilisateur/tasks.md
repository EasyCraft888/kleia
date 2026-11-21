# Tasks

Ask the assistant to add, list, edit, complete or delete your tasks: "add
*call the notary* for November 30th, high priority", "what is left to do?",
"I've called the notary". Each task has a title, and may have a due date
and a priority (low, normal or high; normal by default).

The assistant changes your tasks on its own, without asking for your
validation, unless you changed that rule in the
[configuration](configuration.md#regles-de-validation). After it has read
content from outside (see [External content](contenu-externe.md)), every
change asks for your validation first.

## The task file

Your tasks are kept on your computer, in one text file you can open and edit
with any text editor: `tasks.md`, in the `data` folder of Kleia's
application folder:

- macOS: `~/Library/Application Support/Kleia/data/tasks.md`
- Windows: `%AppData%\Kleia\data\tasks.md`
- Linux: `~/.config/Kleia/data/tasks.md`

It is a Markdown checklist, one task per line:

```md
# Tasks

- [ ] Call the notary <!-- id=t1 due=2026-11-30 priority=high -->
- [x] Renew the passport <!-- id=t2 -->
- [ ] Buy stamps <!-- id=t3 priority=low -->
```

- `[ ]` is a task to do, `[x]` a done one.
- The comment at the end of the line holds the task's id (the assistant
  refers to a task by it), its due date (year-month-day) and its priority.
  A task with no due date has no `due`, a task of normal priority no
  `priority`. Markdown viewers hide the comment.

## Editing the file by hand

The assistant rereads the file every time, so your edits count at once:

- tick a box (`[x]`) to mark a task done, or untick it to reopen it;
- add a line `- [ ] Water the plants`: it becomes a task, and gets its id the
  next time the assistant changes the list;
- headings, notes and blank lines are yours: the assistant leaves them as
  they are, where they are.

Keep each task on one line, and leave the ids as they are: two tasks with
the same id get a new one for the second. When the task with the highest id
is deleted, the next new task may reuse its id.

The file is always written in one go: if something goes wrong while saving,
the previous version stays untouched.
