# Files

The assistant works on your files only inside the folders you allowed in
the [configuration](configuration.md#dossiers-autorises). Kleia's own
folders (settings, journal, conversations) are never opened, even when they
lie inside an allowed folder.

## Search results

When the assistant searches your files, the tool block shows the files
found, directly in the conversation: the file name, its folder, its size and
the date it was last changed. For a search by content, each result also
shows the line number and the matching line.

Click a result to open its preview in the side panel. The preview is read
on your computer only: nothing is sent to the model, and the same folder
rules apply (a file outside the allowed folders, in Kleia's folders, or that
is not a text file cannot be previewed; the panel says why).

## Preview

When the assistant reads a file, the tool block shows its content as plain
text, in a monospace font:

- a long file is cut: a notice says only its beginning is shown, with the
  size of the whole file;
- a file downloaded from the Internet carries the **Downloaded · untrusted**
  badge. Its content is external: reading it marks the conversation (see
  [External content](contenu-externe.md#downloaded-files)).

Files are always shown as text: a file that contains web page markup or
formatting is displayed as is, never interpreted.

## Deleting files

Deleting files always asks for your validation first, unless you changed
that rule. The [validation dialog](validation.md#the-validation-dialog) lists
**every** file the assistant wants to delete; uncheck those you want to
keep, then approve. Deleted files do not go to the trash.
