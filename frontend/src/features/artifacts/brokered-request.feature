# language: en
@F7-5
Feature: A page in the viewer reads data through Kleia
  A page in the viewer has no network. It posts {kleia: "fetch", id, url} to
  its parent window; the viewer asks Kleia for this opening of the page and
  posts {kleia: "fetch-result", id, ...} back to the frame. The viewer hears
  its own frame only, and that one message type only: anything else is
  dropped. The first request to a host asks the user in the viewer, naming
  the page and the host; a page of contaminated origin is never offered
  "Allow for this page". The viewer lists the hosts the page may read from,
  each with its revoke (ADR 0088, "A page reads data through a brokered
  request").

  Scenario: a request of the page is relayed to Kleia and its result posted back to the frame
    Given the user is viewing the page "report.html", which may read from "data.example.com"
    When the page asks for "https://data.example.com/prices.json" as the request "q1"
    Then Kleia reads "https://data.example.com/prices.json" for this opening of the page
    And the frame receives the result of "q1": 200 "application/json" with '{"eur": 1.08}'

  Scenario Outline: <message> is dropped
    Given the user is viewing the page "report.html", whose request to "https://data.example.com/prices.json" was relayed
    When <message> arrives
    Then Kleia reads nothing for the page
    And the frame receives nothing

    Examples:
      | message                             |
      | a request from another window       |
      | a message of another type           |
      | a request whose address is not text |

  Scenario: the first request to a host asks the user, naming the page and the host
    Given the user is viewing the page "report.html", made in a clean conversation
    When the page asks for "https://data.example.com/prices.json" as the request "q1"
    Then the viewer asks whether "report.html" may read from "data.example.com"
    And the viewer offers "Allow for this page", "Allow this time" and "Refuse"
    And the frame receives nothing

  Scenario: a page of a contaminated conversation is never offered "Allow for this page"
    Given the user is viewing the page "feed.html", made in a contaminated conversation
    When the page asks for "https://data.example.com/prices.json" as the request "q1"
    Then the viewer asks whether "feed.html" may read from "data.example.com"
    And the viewer says the page comes from a conversation that read external content
    And the viewer offers "Allow this time" and "Refuse", and no "Allow for this page"

  Scenario: the viewer lists the hosts the page may read from, and the user revokes one
    Given the user is viewing the page "report.html", which may read from "data.example.com" and "api.example.org"
    When the user revokes "data.example.com"
    Then Kleia no longer lets "report.html" read from "data.example.com"
    And the viewer says the page can read from "api.example.org" only
