# 0011 – A handler can raise the untrusted mark, never lower it

- Status: accepted
- Date: 2026-11-21
- Supplements: [ADR 0005](0005-modele-command.md)

## Context

[ADR 0005](0005-modele-command.md) has the `Command` mark a result untrusted
from the tool's declared `Effects`, "never the handler": a module cannot
forget the mark, nor clear it.

The declaration is per tool, but for some tools trust depends on the content
of one call. `files.read` reads the user's own documents, which are trusted,
and also files downloaded from the Internet, which are external content and
may carry a prompt injection (specifications: "lecture de fichiers
téléchargés"). Only the handler can tell, by looking at the file (the system's
download marker, the Downloads folder). Declaring the whole tool `Untrusted`
would taint every conversation that reads a local note; declaring it
`Trusted` would let a downloaded file in unmarked.

## Decision

`command.Output` gets a raise-only flag, `External bool`. The `Command` marks
the result:

```go
res.Untrusted = ran && (effects.Output == Untrusted || out.External)
```

- A handler can **raise** the mark for one result (`External: true`).
- It can never **lower** it: an `Untrusted` declaration marks every result
  of the tool, whatever the handler returns.
- A call that did not run, or that failed, carries no output: the flag is
  ignored.

The marking stays in the `Command` (step 8 of `Execute`); the agent loop and
the contamination rule are unchanged.

## Consequences

- `files.read` and `files.search` declare `Output: Trusted` and set
  `External` for a downloaded file (a content match, for the search).
- The security review of a module now also checks where it sets `External`:
  forgetting it is a missed taint, the risk ADR 0005 removed for declared
  untrusted tools. A tool whose content is always external keeps declaring
  `Untrusted`.
- Plugins (E11) go through the same `Output`: a plugin may raise the mark of
  its results, never lower the one its capabilities imply.
