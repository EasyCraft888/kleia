# language: en
@F7-2
Feature: The assistant makes a web page the user can keep
  The model writes a self-contained web page with the tool artifact.create.
  The page is a file on the user's disk, in Kleia's artifacts folder unless
  the user asked for another allowed folder; Kleia keeps a light record of
  it: where it is, its kind, the conversation that wrote it, the hash of
  what was written and whether that conversation was contaminated. A new
  page never replaces a file, and a page that loads anything from the
  network is refused before anything is written. In the viewer the page is
  served by Kleia with a policy in the response header that forbids every
  request (ADR 0088).

  Background:
    Given the user allowed the folder "Projects"
    And the artifacts folder is "Documents/Kleia", which does not exist yet

  Scenario: a page lands in the artifacts folder, created on first use, with no confirmation
    When the model creates the page "budget" with "<h1>Budget</h1>"
    Then the page is created without asking the user
    And the artifacts folder holds "budget.html" with "<h1>Budget</h1>"
    And the model is told the path of "budget.html" in the artifacts folder

  Scenario: the journal keeps the path, kind, size and hash, never the content
    When the model creates the page "salaries.html" with "<p>Alice earns 98765</p>"
    Then the journal keeps for "artifact.create" the path of "salaries.html", the kind "page", the size 24 and the hash of "<p>Alice earns 98765</p>"
    And the artifacts journal holds no "98765"

  Scenario: the page goes to another allowed folder when the user asked for it
    When the model creates the page "plan.html" with "<p>Plan</p>" in the folder "Projects"
    Then the folder "Projects" holds "plan.html" with "<p>Plan</p>"
    And the artifacts folder does not hold "plan.html"

  Scenario: a name already taken gets a suffix, and no file is replaced
    Given the artifacts folder already holds "report.html" with "first" and "report (2).html" with "second"
    When the model creates the page "report.html" with "<p>third</p>"
    Then the artifacts folder holds "report (3).html" with "<p>third</p>"
    And the artifacts folder holds "report.html" with "first"
    And the artifacts folder holds "report (2).html" with "second"

  Scenario: the record keeps where the page is, its kind, its conversation, its hash and its contamination
    Given the conversation "chat-1" has read external content
    When the model creates the page "chart.html" with "<svg></svg>"
    Then Kleia keeps a record of "chart.html" of kind "page", from the conversation "chat-1", with the hash of "<svg></svg>", contaminated
    And the card of the call names "chart.html" of kind "page" and size 11, with the id of its record

  Scenario Outline: a page that loads <resource> is refused, and nothing is written
    When the model creates the page "dashboard.html" with '<page>'
    Then the call fails with the artifact error "artifact.external_reference" naming "<reference>"
    And the artifacts folder does not hold "dashboard.html"

    Examples:
      | resource                         | page                                                                                  | reference                                     |
      | a script from a server           | <html><script src="https://cdn.example.com/chart.js"></script></html>                 | https://cdn.example.com/chart.js              |
      | a protocol-relative style sheet  | <html><link rel="stylesheet" href="//fonts.example.com/inter.css"></html>             | //fonts.example.com/inter.css                 |
      | an image named in its CSS        | <html><style>body { background: url(http://img.example.com/bg.png) }</style></html>   | http://img.example.com/bg.png                 |
      | a frame from a server            | <html><iframe src="https://tracker.example.com/pixel"></iframe></html>                | https://tracker.example.com/pixel             |

  Scenario: links the user clicks and inline images are not external resources
    When the model creates the page "links.html" with '<a href="https://example.com">Site</a><img src="data:image/png;base64,iVBORw0KGgo=">'
    Then the artifacts folder holds "links.html" with '<a href="https://example.com">Site</a><img src="data:image/png;base64,iVBORw0KGgo=">'

  Scenario: a name of a kind this tool cannot write is refused
    When the model creates the page "notes.docx" with "<p>Notes</p>"
    Then the call fails with the artifact error "artifact.unsupported_kind"
    And the artifacts folder does not hold "notes.docx"

  Scenario: a folder outside the allowed folders is refused
    When the model creates the page "leak.html" with "<p>x</p>" in a folder outside the allowed folders
    Then the page is refused because "the path is outside the allowed folders"
    And the folder outside the allowed folders does not hold "leak.html"

  Scenario: in incognito, the page is written and no record is kept
    Given incognito is on
    When the model creates the page "private.html" with "<p>Private</p>"
    Then the artifacts folder holds "private.html" with "<p>Private</p>"
    And Kleia keeps no record of "private.html"
    And the card of the call names "private.html" with no record id

  Scenario: deleting the conversation removes its records and keeps the files
    Given the model created the page "summary.html" with "<p>Summary</p>" in the conversation "chat-2"
    When the user deletes the conversation "chat-2" that wrote artifacts
    Then Kleia keeps no record of "summary.html"
    And the artifacts folder holds "summary.html" with "<p>Summary</p>"

  Scenario: the viewer is served the page with Kleia's policy in the response header
    Given the artifacts folder already holds "game.html" with "<script>start()</script>"
    When the viewer asks for "game.html" through its view token
    Then the page answers 200 with "<script>start()</script>" as "text/html; charset=utf-8", never sniffed nor cached
    And the page answers with exactly the Content-Security-Policy
      """
      sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' blob: data:; style-src 'unsafe-inline' data:; img-src data: blob:; font-src data:; media-src data: blob:; connect-src 'none'; frame-src 'none'; form-action 'none'; base-uri 'none'
      """
