# language: en
@F16-4
Feature: Document conversion with pandoc, without TeX file reads
  With the pandoc module enabled, the assistant converts documents between
  Markdown, Word (docx), OpenDocument (odt), HTML and PDF through the CLI
  runner (ADR 0053, restated by ADR 0099). The input files are read in the
  allowed folders; writing the converted file is a write, so it asks for
  confirmation, and the output must be in the allowed folders too. pandoc
  always runs with --sandbox; filters, Lua scripts, a data folder, a
  defaults file, a header to include or another PDF engine are never
  allowed, nor extracting media outside the allowed folders. Media are
  extracted only from Word, OpenDocument or EPUB inputs: from a text input,
  a crafted "data:" address made older pandoc versions write elsewhere.

  A PDF is made by TeX, which reads any file a raw "\input" names (audit
  K-9). So a PDF never takes raw TeX from the input: from LaTeX,
  reStructuredText or HTML (whose math spans are TeX) it is refused, from Markdown the raw TeX, the raw
  attributes and the TeX math are turned off, a variable or a metadata
  value holds no backslash nor caret ("^^5c" is TeX for a backslash), and TeX runs with
  "openin_any=p" and "openout_any=p" (paranoid) in its environment.

  The scenarios run a fake "pandoc" that records its arguments and its
  environment; it converts nothing.

  Background:
    Given the program "pandoc" is installed

  @E13-4
  Scenario: converting a Markdown memo to Word is a write, confirmed with the command line as it will run
    Given the allowed folder holds the file "memo.md"
    When the model runs "pandoc.write" with ["memo.md", "--output", "memo.docx"]
    Then a confirmation was asked, showing "pandoc --sandbox <allowed>/memo.md --output <allowed>/memo.docx"
    And the confirmation says the call writes
    And "pandoc" ran with ["--sandbox", "<allowed>/memo.md", "--output", "<allowed>/memo.docx"] in the allowed folder

  Scenario: a Markdown memo to PDF runs with the TeX of the input turned off and TeX paranoid
    Given the allowed folder holds the file "memo.md"
    And Kleia's environment holds "openin_any=a" and "openout_any=a"
    When the model runs "pandoc.write" with ["memo.md", "-o", "memo.pdf"]
    Then the program call succeeds
    And "pandoc" ran with ["--sandbox", "<allowed>/memo.md", "-o", "<allowed>/memo.pdf"] and a reader of its own
    And pandoc read the input as "markdown" with "raw_tex, raw_attribute, tex_math_dollars, tex_math_single_backslash, tex_math_double_backslash" turned off
    And "pandoc" saw the variable "openin_any=p", and no other value of it
    And "pandoc" saw the variable "openout_any=p", and no other value of it

  Scenario: a Markdown reader the model names is replaced, not doubled, for a PDF
    Given the allowed folder holds the file "memo.md"
    When the model runs "pandoc.write" with ["memo.md", "--from", "markdown", "--to", "pdf", "-o", "memo.out"]
    Then "pandoc" ran with ["--sandbox", "<allowed>/memo.md", "--to", "pdf", "-o", "<allowed>/memo.out"] and a reader of its own
    And pandoc read the input as "markdown" with "raw_tex, raw_attribute, tex_math_dollars, tex_math_single_backslash, tex_math_double_backslash" turned off

  Scenario Outline: a PDF from LaTeX, reStructuredText or HTML is refused before anything runs (<case>)
    When the model runs "pandoc.write" with <args>
    Then the program call ends with "invalid_args" and the code "pandoc.pdf_from_tex"
    And "pandoc" never ran

    Examples:
      | case                               | args                                                     |
      | LaTeX named by --from              | ["memo.tex", "--from", "latex", "-o", "memo.pdf"]        |
      | LaTeX named by -f, PDF by --to     | ["notes.txt", "-f", "latex", "--to", "pdf", "-o", "n.x"] |
      | reStructuredText named by --from   | ["memo.rst", "--from=rst", "-o", "memo.pdf"]             |
      | HTML, whose math is TeX            | ["memo.html", "-o", "memo.pdf"]                          |
      | a .tex input with no --from        | ["memo.tex", "-o", "memo.pdf"]                           |
      | a .ltx input with no --from        | ["memo.ltx", "-o", "memo.pdf"]                           |
      | a .rst input with no --from        | ["memo.rst", "-o", "Memo.PDF"]                           |
      | a .tex among Markdown inputs       | ["memo.md", "annex.tex", "-o", "memo.pdf"]               |

  Scenario: LaTeX to Word is not a PDF, so it runs
    Given the allowed folder holds the file "memo.tex"
    When the model runs "pandoc.write" with ["memo.tex", "--from", "latex", "-o", "memo.docx"]
    Then the program call succeeds
    And "pandoc" ran with ["--sandbox", "<allowed>/memo.tex", "--from", "latex", "-o", "<allowed>/memo.docx"] in the allowed folder

  @E13-4
  Scenario: printing the conversion reads only, and runs on its own
    Given the allowed folder holds the file "memo.md"
    When the model runs "pandoc.read" with ["memo.md", "--to", "html"]
    Then the program call succeeds
    And no confirmation was asked for the program
    And "pandoc" ran with ["--sandbox", "<allowed>/memo.md", "--to", "html"] in the allowed folder

  @E13-4
  Scenario: writing a file through the read tool is refused
    When the model runs "pandoc.read" with ["memo.md", "-o", "memo.docx"]
    Then the program call ends with "invalid_args" and the code "cli.wrong_effect"
    And "pandoc" never ran

  Scenario Outline: filters, scripts, another PDF engine and files outside the allowed folders are refused (<case>)
    When the model runs "pandoc.write" with <args>
    Then the program call ends with "invalid_args" and the code "<code>"
    And "pandoc" never ran

    Examples:
      | case                             | args                                                                                      | code                  |
      | a filter                         | ["memo.md", "--filter", "evil", "-o", "memo.docx"]                                        | cli.flag_not_allowed  |
      | a Lua filter                     | ["memo.md", "--lua-filter=steal.lua", "-o", "memo.docx"]                                  | cli.flag_not_allowed  |
      | a Lua filter, short              | ["memo.md", "-L", "steal.lua", "-o", "memo.docx"]                                         | cli.flag_not_allowed  |
      | a data folder                    | ["memo.md", "--data-dir", "/tmp", "-o", "memo.docx"]                                      | cli.flag_not_allowed  |
      | a defaults file                  | ["memo.md", "--defaults", "d.yaml", "-o", "memo.docx"]                                    | cli.flag_not_allowed  |
      | a header to include              | ["memo.md", "--include-in-header", "<outside>/h.tex", "-o", "memo.pdf"]                   | cli.flag_not_allowed  |
      | another PDF engine               | ["memo.md", "--pdf-engine=/bin/sh", "-o", "memo.pdf"]                                     | cli.flag_not_allowed  |
      | a flag as the output             | ["memo.md", "-o", "--lua-filter=steal.lua"]                                               | cli.flag_value        |
      | TeX in a variable of a PDF       | ["memo.md", "--to", "pdf", "-V", "header-includes=\\\\input{/etc/passwd}", "-o", "m.pdf"] | cli.flag_value        |
      | TeX caret notation in a variable | ["memo.md", "-V", "header-includes=^^5cinput{/etc/passwd}", "-o", "m.pdf"]                | cli.flag_value        |
      | media extracted outside          | ["memo.docx", "--extract-media", "<outside>/media", "-o", "m.md"]                         | files.outside_folders |
      | media extracted from Markdown    | ["memo.md", "--extract-media", "media", "-o", "memo.docx"]                                | cli.flag_value        |
      | media extracted from HTML        | ["memo.html", "--extract-media", "media", "-o", "memo.md"]                                | cli.flag_value        |
      | a Word output outside            | ["memo.md", "-o", "<outside>/memo.docx"]                                                  | files.outside_folders |
      | a PDF output outside             | ["memo.md", "-o", "<outside>/memo.pdf"]                                                   | files.outside_folders |
      | an input outside                 | ["<outside>/secret.md", "-o", "memo.docx"]                                                | files.outside_folders |
