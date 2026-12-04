# language: en
@F7-12
Feature: The viewer asks about a domain the way Claude Code does
  The first time a page reads from a domain, the viewer asks the user,
  naming the page and the host. A page of clean origin is offered "Allow
  this time", "Allow <domain>, don’t ask again" and "Refuse"; a page of any
  other origin only "Allow this time" and "Refuse", and so is a host with
  no registrable domain (a public suffix such as github.io), or a page
  under a rule that confirms, which Kleia never loosens. "Don’t ask again" saves
  a permission rule for the domain. Above the page, "This page can read
  from" lists the domains its rules allow and this opening's approvals, each
  with its revoke (ADR 0088).

  Scenario: a clean page is offered three answers, naming the domain
    Given the user is viewing the page "report.html", made in a clean conversation
    When the page asks for "https://data.example.com/prices.json" as the request "q1"
    Then the viewer asks whether "report.html" may read from "data.example.com"
    And the viewer offers "Allow this time", "Allow example.com, don’t ask again" and "Refuse"
    And the frame receives nothing

  Scenario: a page of a contaminated conversation is offered two answers
    Given the user is viewing the page "feed.html", made in a contaminated conversation
    When the page asks for "https://data.example.com/prices.json" as the request "q1"
    Then the viewer asks whether "feed.html" may read from "data.example.com"
    And the viewer says the page comes from a conversation that read external content
    And the viewer offers "Allow this time" and "Refuse" only

  Scenario: a host that is a public suffix is not offered "don’t ask again"
    Given the user is viewing the page "report.html", made in a clean conversation
    When the page asks for "https://github.io/prices.json" as the request "q1"
    Then the viewer asks whether "report.html" may read from "github.io"
    And the viewer offers "Allow this time" and "Refuse" only

  Scenario: under a rule that confirms, a clean page is not offered "don’t ask again"
    Given the user is viewing the page "report.html", made in a clean conversation, under a rule that confirms
    When the page asks for "https://data.example.com/prices.json" as the request "q1"
    Then the viewer asks whether "report.html" may read from "data.example.com"
    And the viewer offers "Allow this time" and "Refuse" only

  Scenario: "don’t ask again" saves the rule and the request goes on
    Given the viewer asks whether "report.html" may read from "data.example.com" for the request "q1"
    When the user chooses "Allow example.com, don’t ask again"
    Then Kleia is told to allow "data.example.com" for good
    And the frame receives the result of "q1": 200 "application/json" with '{"eur": 1.08}'
    And the viewer says the page can read from "example.com" only

  Scenario: "This page can read from" lists the domains of the rules and this time's, and the user revokes one
    Given the user is viewing the page "report.html", which may read from "example.com" by a rule and "example.org" this time
    When the user revokes "example.com"
    Then Kleia is told to revoke "example.com" for this opening of the page
    And the viewer says the page can read from "example.org" only
