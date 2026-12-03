# language: en
@F7-3
Feature: A scripted page from a contaminated conversation needs confirmation
  A conversation that has read external content may have been steered into
  writing a page whose script does harm once opened. Writing a page that
  holds script (a script element, an inline event handler or a
  javascript: address, found by parsing the HTML) from such a conversation
  is confirmed one call at a time, whatever the user's rule for the tool,
  short of forbidden. The dialog says so in Kleia's own words, as codes the
  interface translates, and names the script found; it offers "yes, this
  time" only, and no approval or grant covers it. A page without script
  follows the tool's ordinary policy, and a clean conversation is unchanged
  (ADR 0088, "Contamination at write time").

  Background:
    Given the user allowed the folder "Projects"
    And the artifacts folder is "Documents/Kleia", which does not exist yet

  Scenario Outline: a page with <script> from a contaminated conversation asks, in Kleia's words, naming it
    Given the conversation "chat-1" has read external content
    When the model creates the page "game.html" with '<page>'
    Then the user is asked to confirm the page "game.html", because it has script and the conversation is contaminated
    And the confirmation names the script found "<found>"
    And the confirmation offers "yes, this time" only

    Examples:
      | script                          | page                                    | found       |
      | a script element                | <script>start()</script>                | script      |
      | an inline event handler         | <button onclick="start()">Play</button> | onclick     |
      | a javascript: address           | <a href="javascript:start()">Play</a>   | javascript: |
      | a disguised javascript: address | <a href=" JavaScript:start()">Play</a>  | javascript: |

  Scenario: "always, even in contaminated conversations" does not cover the next scripted page
    Given the conversation "chat-1" has read external content
    And the user answered "yes, always, even in contaminated conversations" for this conversation to the page "one.html" with "<script>one()</script>"
    When the model creates the page "two.html" with "<script>two()</script>"
    Then the user was asked to confirm a page 2 times
    And no grant was saved for artifact pages, in the conversation nor in the user's defaults

  Scenario: a grant of the user's defaults does not cover a scripted page
    Given the conversation "chat-1" has read external content
    And the user's settings trust artifact pages even in contaminated conversations
    When the model creates the page "game.html" with "<script>start()</script>"
    Then the user is asked to confirm the page "game.html", because it has script and the conversation is contaminated

  Scenario: refused, the scripted page is not written and the model is told
    Given the conversation "chat-1" has read external content
    And the user refuses the page
    When the model creates the page "game.html" with "<script>start()</script>"
    Then the page is refused by the user and the model is told so
    And the artifacts folder does not hold "game.html"

  Scenario: a page without script from a contaminated conversation follows the ordinary policy
    Given the conversation "chat-1" has read external content
    And the user's settings trust artifact pages even in contaminated conversations
    When the model creates the page "chart.html" with "<svg></svg>"
    Then the page is created without asking the user

  Scenario: a scripted page from a clean conversation is written without a dialog
    When the model creates the page "game.html" with "<script>start()</script>"
    Then the page is created without asking the user
    And the artifacts folder holds "game.html" with "<script>start()</script>"
