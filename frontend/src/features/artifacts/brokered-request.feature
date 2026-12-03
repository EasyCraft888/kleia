# language: en
@F7-5
Feature: A page in the viewer reads data through Kleia
  A page in the viewer has no network. It posts {kleia: "fetch", id, url} to
  its parent window; the viewer asks Kleia for this opening of the page and
  posts {kleia: "fetch-result", id, ...} back to the frame. The viewer hears
  its own frame only, and that one message type only: anything else is
  dropped. The first request to a domain asks the user in the viewer
  (F7-12, approved-domains.feature) (ADR 0088, "A page reads data through a
  brokered request").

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
