# language: en
@markdown-reader
Feature: Markdown reader
  Answers, notes, help pages and Markdown files are read through one
  reader, which renders GitHub Markdown the way the best assistants do:
  lists with their markers, code blocks with their language, highlighting
  and Copy, tables that copy as spreadsheet rows, callouts, math and
  diagrams. A streamed answer renders block by block, without flashing
  half-written syntax. The reader stays safe (ADR 0006, ADR 0046): no raw
  HTML, no remote image, no link that navigates the app, and every library
  is bundled with the app.

  Scenario: lists keep their markers
    Given the Markdown:
      """
      - bread
      - milk

      1. first
      2. second
      """
    Then I see a bulleted list of "bread, milk"
    And I see a numbered list of "first, second"

  Scenario: a code block shows its language and copies its code
    Given the Markdown:
      """
      ~~~python
      print("hello")
      ~~~
      """
    Then I see a code block in "python"
    When I click "Copy code"
    Then the clipboard holds 'print("hello")'
    And the button reads "Copied"

  Scenario: a code block is highlighted in the theme
    Given the Markdown:
      """
      ~~~ts
      const answer: number = 42
      ~~~
      """
    Then the code block is highlighted

  Scenario: a table copies as rows a spreadsheet pastes
    Given the Markdown:
      """
      | Item  | Price |
      | ----- | ----- |
      | Bread | 2     |
      """
    When I click "Copy table"
    Then the clipboard holds the rows "Item\tPrice" and "Bread\t2"

  Scenario: a GitHub alert is a callout
    Given the Markdown:
      """
      > [!TIP]
      > Save with Cmd+S.
      """
    Then I see the callout "Tip" reading "Save with Cmd+S."

  Scenario: math is typeset, prices are not
    Given the Markdown:
      """
      The area is $$\pi r^2$$, and it costs $5 or $10.
      """
    Then I see a typeset formula
    And I see the text "it costs $5 or $10."

  Scenario: a diagram is drawn, and its source is one click away
    Given Mermaid draws diagrams
    And the Markdown:
      """
      ~~~mermaid
      graph TD
        A --> B
      ~~~
      """
    Then I see the diagram
    When I click "Source"
    Then I see the diagram source "graph TD"

  Scenario: a streamed answer never flashes half-written syntax
    Given an answer streams "Here is the **key"
    Then I see "key" in bold
    When the answer goes on with " point** and more"
    Then I now see "key point" in bold
    And the first paragraph was not rendered again

  Scenario: raw HTML and remote images stay inert
    Given the Markdown:
      """
      Before <script>alert(1)</script> ![pixel](https://tracker.example/p.png)
      """
    Then the page holds no script and no image
    And I see the text "[image: pixel]"
