# 0072 – Data queries through a locked DuckDB

- Status: accepted
- Date: 2026-11-26
- Supplements: [0053](0053-allowlisted-cli-runner.md)

## Context

Users ask for computations over a whole spreadsheet or data export ("the
total of column X by month in this spreadsheet"). Reading the file through
`files.read` gives the model its first rows, not a total. DuckDB computes
over CSV, Parquet, JSON and Excel files with SQL, from one installed
binary.

DuckDB does not fit the CLI runner's profile format
([ADR 0053](0053-allowlisted-cli-runner.md)): its arguments are SQL, and
SQL can write files (`COPY … TO`), open databases (`ATTACH`), install and
load extensions, reach the network (`httpfs`), change its own settings and,
in the shell, run dot commands (`.shell`). An argv allowlist cannot see
inside a query; a SQL parser of Kleia's would be a second, weaker DuckDB.
The lock has to be DuckDB's own.

## Decision

**A dedicated module, not a profile.** `internal/modules/duckdb`
(privileged, `Programs: ["duckdb"]`, off by default, wired only in
`cmd/assistant`) has one tool, `duckdb.query {sql, files[], cwd?}`:
`ReadOnly`, `Untrusted` (source `cli`), default level Auto. It reuses the
runner's pieces: `cli.WorkDir`, `cli.CheckPath(…, PathIn)`,
`cli.Environment`, `cli.Missing`, `cli.Format`, `cli.Display` and the
command view. The approval window shows the full command line, the folder
and the effect `read`.

**The files are declared.** `files[]` holds 1..N exact file paths, each
checked by `fsguard` for reading; a folder or a glob is refused
(`invalid_args`), an empty list is `duckdb.no_file`. The checks run before
DuckDB is located or started.

**Kleia builds the command line:**

```text
duckdb -bail -csv -init <empty file in the call's temp folder> \
  -cmd <prelude> -c "SELECT * FROM query('<sql, quotes doubled>')"
```

No database positional: the database is in memory. The empty init file
keeps `~/.duckdbrc` out. `-csv` fixes the output format.

**The prelude locks DuckDB, in this order:**

1. `SET autoinstall_known_extensions=false`;
2. `SET autoload_known_extensions=false`;
3. `SET allowed_paths=[<the declared files>]`;
4. `LOAD excel`, only when a declared file is `.xlsx`;
5. `SET temp_directory='<the call's temp folder>/spill'`;
6. `SET enable_external_access=false`;
7. `SET lock_configuration=true`.

Autoinstall and autoload go first, so nothing before them (the `LOAD`
included) can fetch or load an extension by itself. Each declared file is
allowed in three forms, all the file `fsguard` checked: as declared, joined
to the working folder and cleaned, and resolved (symlinks followed); the
tool's description tells the model to write each path in the SQL exactly as
declared. External access off with `allowed_paths` lets DuckDB read those
files and nothing else: no other file, no HTTP reader. `temp_directory`
puts what an in-memory DuckDB spills to disk in the call's private temp
folder, removed afterwards, rather than a `.tmp` folder in the working
folder. It is set while external access is still on: DuckDB refuses to
change its temporary directory once external access is off (the
real-binary test reads the setting back). No extension is installed or loaded
behind the query's back, and the configuration can no longer change. The
excel extension is loaded before external access is cut; Kleia never
installs an extension. When the prelude loaded `excel` and DuckDB fails
naming that extension as not found, the call is
`duckdb.extension_missing {extension: excel}`, and the user guide gives the
one-time `INSTALL excel`; any other failure is an ordinary result.

**The model's SQL runs inside `query()`**, which accepts a single `SELECT`:
`COPY`, `ATTACH`, `SET`, `INSTALL`, `LOAD`, a second statement and dot
commands fail as SQL. `allowed_paths` may also allow writing to a declared
file; `query()` is what closes that. **`-bail`** makes DuckDB stop at the
first error, so a prelude that fails runs no query: the lock fails closed.

**A version check** of the located binary (`duckdb -init <empty file>
--version`, so `~/.duckdbrc` stays out of it too): below the minimum,
**1.4.1**, the call is `duckdb.version_unsupported {found, min}` and no
query runs. A success is remembered per binary; a failure is checked again
on the next call, so an updated DuckDB is picked up without a restart. The
minimum is the version the real-binary tests run against in CI.

**Output**: what DuckDB prints, as CSV, capped at 64 KiB per output with the
runner's truncation note (`cli.Format`); no row cap. A SQL error is a
result (non-zero exit and stderr) the model can fix. Timeout two minutes.

**Never a write.** There is no `duckdb.write`. Exporting a result or a
confirmed write goes through `files.write`, pandoc or `bash.run`, confirmed
every time.

**Proof against the real binary.** The acceptance scenarios
(`features/cli/duckdb.feature`) run on the fake program and check the
command line Kleia builds. What DuckDB refuses is checked by
`internal/modules/duckdb/duckdb_real_test.go` against the real DuckDB: an
undeclared file, `/etc/passwd`, `glob()`, `read_text` and `read_blob` of
other files, `COPY … TO` a declared file (left unchanged), `ATTACH`,
`INSTALL httpfs`, `SET enable_external_access=true`, dot commands, a quote
trying to close the `query()` wrapper, a failing prelude, the cap; and what
must work: a relative path as declared, a folder reached through a symlink,
quotes doubled and read back, the spill folder in the call's temp folder. The tests skip where DuckDB is
not installed, unless `KLEIA_REQUIRE_DUCKDB=1`; CI installs DuckDB 1.4.1
on Linux, pinned and checked against its sha256, as a setup step, and sets
it.

## Consequences

- The agent computes over whole files, read-only, with no confirmation, and
  DuckDB's own lock, not a parser of Kleia's, decides what SQL may do.
- The lock rests on DuckDB settings (`allowed_paths`,
  `enable_external_access`, `lock_configuration`) and on `query()`. A
  DuckDB release that changed them is caught by the real-binary tests when
  the CI pin moves; the minimum version moves with it.
- YAML and SQLite `.db` files, and jq, yq and sqlite3, are out of this
  module (a parked E13 ticket).
- Excel needs a one-time manual install of the extension.
