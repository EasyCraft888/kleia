# Files

The assistant works on your files only inside the folders you allowed in
the [configuration](configuration.md#allowed-folders). Some files and
folders stay protected even inside an allowed folder.

## Protected files and folders

These are **never opened**, neither read nor changed:

- Kleia's own folders (settings, journal, conversations);
- your SSH folder (`~/.ssh`), which holds your private keys;
- your git credentials (`~/.git-credentials`, and the `credentials` file of
  the git configuration folder, `~/.config/git`).
- rclone's configuration, which holds the tokens of your cloud remotes
  (`~/.config/rclone`, `~/.rclone.conf`, `%APPDATA%\rclone` on Windows,
  and the `rclone.conf` next to the rclone program, when Kleia finds rclone
  at start).

These are read, but **never changed**:

- every `.git` folder (and the `.git` file of a worktree), wherever it lies;
- your git configuration (`~/.gitconfig`, `~/.config/git`);
- your shell startup files (`~/.zshrc`, `~/.zshenv`, `~/.zprofile`,
  `~/.zlogin`, `~/.zlogout`, `~/.bashrc`, `~/.bash_profile`,
  `~/.bash_login`, `~/.bash_logout`, `~/.profile`) and your fish and
  PowerShell profiles (`~/.config/fish`, `~/.config/powershell`,
  `Documents/PowerShell`, `Documents/WindowsPowerShell`).

When `XDG_CONFIG_HOME` is set, its `git`, `fish` and `powershell` folders
are protected the same way, and its `rclone` folder and git `credentials`
file are never opened.

Why: a program you run later reads these files and runs the commands they
hold, without asking you. A git hook runs on your next commit, a shell
startup file on your next terminal. A change there would escape every
approval. A private key or a token, once read, would reach the model.

A refused request tells the assistant that the path is protected; nothing is
changed. To change one of these files, edit it yourself. Moving or renaming
a folder that merely contains a git repository still works, but not a
folder that holds Kleia's folders or your configuration (your home folder,
`~/.config`, `~/Documents`).

## Search results

When the assistant searches your files, the tool block shows the files
found, directly in the conversation: the file name, its folder, its size and
the date it was last changed. For a search by content, each result also
shows the line number and the matching line.

Search is faster when [ripgrep](https://github.com/BurntSushi/ripgrep) is
installed on your computer: Kleia uses it on its own, with the same
results and the same folder rules.

Click a result to open its preview in the side panel. The preview is read
on your computer only: nothing is sent to the model, and the same folder
rules apply (a file outside the allowed folders, in a
[protected folder](#protected-files-and-folders), or that is not a text
file cannot be previewed; the panel says why).

## Reading documents

Besides text files, the assistant reads the PDF, Word, Excel, PowerPoint,
OpenDocument and image files of the allowed folders, converted to text by
the module that **Settings › Documents** gives their type, exactly as for an
attached file (see [Documents](documents.md)). When no module reads the
type, the file is too large or protected by a password, or no text is found
in it, the assistant says why it cannot read it. The preview in the side
panel still shows text files only.

## Preview

When the assistant reads a file, the tool block shows its content as plain
text, in a monospace font:

- a long file is cut: a notice says only its beginning is shown, with the
  size of the whole file;
- a file downloaded from the Internet carries the **Downloaded · untrusted**
  badge. Its content is external: reading it marks the conversation (see
  [External content](external-content.md#downloaded-files)).

Files are shown as text: a file that contains web page markup is
displayed as is, never interpreted. A Markdown file (`.md`) is the
exception: it is formatted by the [reader](reading.md), with its headings,
lists, tables, code, math and diagrams. Switch to **Source** to see its text
as is, and back to **Rendered**. Even formatted, its web page markup is
never run, its images from the Internet are not loaded and its links open in
your browser.

## Deleting files

Deleting files always asks for your validation first, unless you changed
that rule. The [validation dialog](validation.md#the-validation-dialog) lists
**every** file the assistant wants to delete; uncheck those you want to
keep, then approve. Deleted files do not go to the trash.
