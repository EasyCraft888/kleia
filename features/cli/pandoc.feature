# language: en
Feature: Document conversion with pandoc
  With the pandoc module enabled, the assistant converts documents between
  Markdown, Word (docx), OpenDocument (odt), HTML and PDF. The input files
  are read in the allowed folders; writing the converted file is a write,
  so it asks for confirmation, and the output must be in the allowed
  folders too. pandoc always runs with --sandbox; filters, Lua scripts, a
  data folder or defaults file are never allowed, nor extracting media
  outside the allowed folders. For a PDF, raw LaTeX is dropped: it could
  read any file of the computer.

  Background:
    Given the program "pandoc" is installed

  @E13-4
  Scenario: the assistant drafts a memo in Markdown and exports it to Word
    When the model writes the file "memo.md" with:
      """
      # Budget 2027

      We keep the travel budget flat.
      """
    And the model runs "pandoc.write" with ["memo.md", "--output", "memo.docx"]
    Then a confirmation was asked, showing "pandoc --sandbox <allowed>/memo.md --output <allowed>/memo.docx"
    And the confirmation says the call writes
    And the allowed folder holds "memo.docx", converted from:
      """
      # Budget 2027

      We keep the travel budget flat.
      """

  @E13-4
  Scenario: exporting to PDF drops raw LaTeX
    Given the allowed folder holds the file "memo.md"
    When the model runs "pandoc.write" with ["memo.md", "-o", "memo.pdf"]
    Then "pandoc" ran with ["--sandbox", "<allowed>/memo.md", "-o", "<allowed>/memo.pdf", "--from=markdown-raw_tex-raw_attribute"] in the allowed folder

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

  @E13-4
  Scenario Outline: filters, scripts and files outside the allowed folders are refused
    When the model runs "pandoc.write" with <args>
    Then the program call ends with "invalid_args" and the code "<code>"
    And "pandoc" never ran

    Examples:
      | args                                                                | code                  |
      | ["memo.md", "--filter", "evil", "-o", "memo.docx"]                  | cli.flag_not_allowed  |
      | ["memo.md", "--lua-filter=steal.lua", "-o", "memo.docx"]            | cli.flag_not_allowed  |
      | ["memo.md", "-L", "steal.lua", "-o", "memo.docx"]                   | cli.flag_not_allowed  |
      | ["memo.md", "--data-dir", "/tmp", "-o", "memo.docx"]                | cli.flag_not_allowed  |
      | ["memo.md", "--defaults", "d.yaml", "-o", "memo.docx"]              | cli.flag_not_allowed  |
      | ["memo.md", "--pdf-engine=/bin/sh", "-o", "memo.pdf"]               | cli.flag_not_allowed  |
      | ["memo.md", "-o", "--lua-filter=steal.lua"]                         | cli.flag_value        |
      | ["memo.docx", "--extract-media", "<outside>/media", "-o", "m.md"]   | files.outside_folders |
      | ["memo.md", "-o", "<outside>/memo.docx"]                            | files.outside_folders |
      | ["<outside>/secret.md", "-o", "memo.docx"]                          | files.outside_folders |
      | ["memo.md", "--to", "pdf", "-V", "header-includes=\\\\input{/etc/passwd}", "-o", "m.pdf"] | cli.flag_value |
