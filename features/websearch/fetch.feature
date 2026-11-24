# language: en
@E9-7
Feature: Read a web page
  The web search module also gives the model the tool "websearch.fetch": it
  downloads a page and extracts its main text on the computer (title,
  address, body without menus, banners or footers), so the model can read
  more than a search snippet. No reader service sees the address.

  The model chooses the address, so Kleia never reads what is on the
  computer or its local network. Only web pages (HTML, plain text) are
  read, and the model receives at most 20,000 characters of a page. A page
  is external content: once read, the conversation is tainted. Pages are
  replayed from testdata/: no scenario uses the network.

  Background:
    Given the permission of "websearch.fetch" is "auto" in the settings
    And the user enabled the web search module in the settings with the API key "tvly-module-key"

  Scenario: the model receives the title, the address and the main text of the page
    Given the page replays the response "article.cassette"
    And the model reads the page "https://blog.example.org/hexagonal" then answers "Here is a summary."
    When the user asks Kleia "Summarise this article"
    Then the model receives the page titled "Hexagonal architecture explained" from "https://blog.example.org/hexagonal"
    And the page text the model receives includes "the core never imports an adapter"
    And the page text the model receives does not include "All rights reserved"
    And the conversation is tainted

  Scenario Outline: an address on the computer or the local network is refused before anything is sent
    Given the page replays the response "article.cassette"
    And the model reads the page "<address>" then answers "I cannot read it."
    When the user asks Kleia "Read this page"
    Then the model is told the page read failed with "the address is on this computer or its local network: Kleia does not read it"
    And no request reached the provider

    Examples:
      | address                                  |
      | http://localhost:8080/admin              |
      | http://192.168.1.1/                      |
      | http://169.254.169.254/latest/meta-data/ |
      | http://[::1]:9000/                       |

  Scenario: an address that is not a web address is refused
    Given the model reads the page "file:///etc/passwd" then answers "I cannot read it."
    When the user asks Kleia "Read this file"
    Then the model is told the page read failed with "the address is not a web address (http or https)"
    And no request reached the provider

  Scenario Outline: a response the reader cannot use becomes a fixed message, never the server's content
    Given the page replays the response "<response>"
    And the model reads the page "https://example.org/page" then answers "I cannot read it."
    When the user asks Kleia "Read this page"
    Then the model is told the page read failed with "<message>"
    And the model receives nothing the server sent

    Examples:
      | response             | message                                                           |
      | document.cassette    | the address is not a web page (only HTML and plain text are read) |
      | script_only.cassette | the page has no readable text (it may be built by scripts)        |
      | not_found.cassette   | the page could not be read                                        |

  Scenario: a long page is cut at 20,000 characters, and the model is told so
    Given the page replays the response "long.cassette"
    And the model reads the page "https://example.org/long.txt" then answers "It is long."
    When the user asks Kleia "Read this page"
    Then the page text the model receives holds 20000 characters of the page
    And the model is told that 5000 more characters were not read
