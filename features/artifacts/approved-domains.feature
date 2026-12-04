# language: en
@F7-12
Feature: A page reads from the domains the user approved
  The viewer asks the user the first time a page reads from a domain, with
  the answers Claude Code offers: "Allow this time" holds for this opening
  of the page, "Allow <domain>, don't ask again" saves an allow rule of the
  user on artifact.fetch bounded by the domains kind, in the same settings
  as Settings › Permissions, and "Refuse" remembers nothing. A domain is the
  registrable domain of the host (eTLD+1, Public Suffix List): a rule for
  example.com covers its subdomains, a public suffix is never one, and an
  IP address is its own domain. Such a rule holds for every page of clean
  origin, now and later, changed or not; a page of any other origin is
  always asked, and never offered "don't ask again". A rule that forbids
  is read first and refuses without asking, a "this time" included. The
  rule-less default level of artifact.fetch never counts as an approval;
  and the viewer's answer is the only question: a request the user allowed
  is never asked about again in the thread (ADR 0088, ADR 0079).

  Background:
    Given the user allowed the folder "Projects"
    And the artifacts folder is "Documents/Kleia", which does not exist yet
    And the model created the page "prices.html" with "<script>show()</script>" in the conversation "chat-1"
    And the site "data.example.com" answers "/prices.json" with '{"eur": 1.08}' as "application/json"

  Scenario: "don't ask again" from a clean page saves an allow rule for the registrable domain
    Given the user opened "prices.html" in the viewer
    And the page was refused "http://data.example.com/prices.json", the viewer asking the user about "data.example.com" of the domain "example.com"
    When the user allows "data.example.com" and is not to be asked again
    Then the user's permissions allow "artifact.fetch" within the domains "example.com"
    And this opening of the page can read from "example.com" by a rule

  Scenario: another clean page reads a subdomain of an approved domain without asking
    Given the user said not to ask again about "data.example.com" from "prices.html"
    And the model created the page "dashboard.html" with "<script>draw()</script>" in the conversation "chat-1"
    And the user opened "dashboard.html" in the viewer
    When the page reads "http://api.example.com/prices.json"
    Then the page receives 200 "application/json" with '{"eur": 1.08}'
    And the thread asked the user nothing about the request

  Scenario: a page the model changed still reads an approved domain without asking
    Given the user said not to ask again about "data.example.com" from "prices.html"
    And the model since rewrote the page "prices.html" with "<script>show(2)</script>"
    And the user opened "prices.html" in the viewer again
    When the page reads "http://api.example.com/prices.json"
    Then the page receives 200 "application/json" with '{"eur": 1.08}'
    And this opening of the page can read from "example.com" by a rule

  Scenario Outline: a public suffix, "<suffix>", is never a domain a rule may allow
    When the user saves in Settings › Permissions a rule allowing "artifact.fetch" within the domains "<suffix>"
    Then the save is refused with "permissions.domain_public_suffix" for the domain "<suffix>"
    And the user's permissions hold no rule for "artifact.fetch"

    Examples:
      | suffix    |
      | com       |
      | co.uk     |
      | github.io |

  Scenario: a rule for one site under a public suffix does not cover its neighbour
    Given the user allowed in Settings › Permissions "artifact.fetch" within the domains "a.github.io"
    And the user opened "prices.html" in the viewer
    When the page reads "http://b.github.io/prices.json"
    Then the page is refused with "artifact.fetch_refused", the viewer asking the user about "b.github.io"
    And the site received nothing
    And reading "http://a.github.io/prices.json" needs no question

  Scenario Outline: a page <origin> is asked even about a domain a rule allows
    Given the user said not to ask again about "data.example.com" from "prices.html"
    And the page "feed.html" <origin>
    And the user opened "feed.html" in the viewer
    When the page reads "http://data.example.com/prices.json"
    Then the page is refused with "artifact.fetch_refused", the viewer asking the user about "data.example.com"
    And the viewer was told the page is of <kind> origin
    And this opening of the page can read from no domain

    Examples:
      | origin                                 | kind         |
      | made in a contaminated conversation    | contaminated |
      | edited outside Kleia since it was made | unknown      |
      | Kleia keeps no record of               | unknown      |

  Scenario: "don't ask again" is refused for a page of a contaminated conversation
    Given the page "feed.html" made in a contaminated conversation
    And the user opened "feed.html" in the viewer
    When the user allows "data.example.com" and is not to be asked again
    Then the approval is refused with "artifact.fetch_refused"
    And the user's permissions hold no rule for "artifact.fetch"
    And reading "http://data.example.com/prices.json" still asks the user about "data.example.com"

  Scenario: a rule that forbids artifact.fetch refuses without asking
    Given the user's rule for "artifact.fetch" is forbidden
    And the user opened "prices.html" in the viewer
    When the page reads "http://data.example.com/prices.json"
    Then the page is refused with "artifact.fetch_forbidden"
    And the site received nothing

  Scenario: a rule that forbids the domains outside its own refuses them without asking
    Given the user allowed in Settings › Permissions "artifact.fetch" within the domains "example.com", forbidden outside
    And the user opened "prices.html" in the viewer
    And the user allowed "data.example.org" this time
    When the page reads "http://data.example.org/prices.json"
    Then the page is refused with "artifact.fetch_forbidden"
    And the site received nothing

  Scenario: a domain outside a rule, allowed this time, is read with no question in the thread
    Given the user allowed in Settings › Permissions "artifact.fetch" within the domains "example.com"
    And the name "data.other.org" resolves to "203.0.113.10"
    And the user opened "prices.html" in the viewer
    And the user allowed "data.other.org" this time
    When the page reads "http://data.other.org/prices.json"
    Then the page receives 200 "application/json" with '{"eur": 1.08}'
    And the thread asked the user nothing about the request

  Scenario Outline: "don't ask again" is not offered under a rule that confirms, <rule>, and never loosens it
    Given the user's rule for "<pattern>" confirms within the domains "example.com", forbidden outside
    And the user opened "prices.html" in the viewer
    When the page reads "http://data.example.com/prices.json"
    Then the page is refused with "artifact.fetch_refused", the viewer asking the user about "data.example.com"
    And the viewer is not offered "don't ask again"
    When the user allows "data.example.com" and is not to be asked again
    Then the approval is refused with "artifact.fetch_refused"
    And the user's permissions still confirm "<pattern>" within the domains "example.com", forbidden outside
    And reading "http://data.other.org/prices.json" is refused with "artifact.fetch_forbidden"

    Examples:
      | rule                 | pattern        |
      | the tool's own       | artifact.fetch |
      | a catch-all          | *              |

  Scenario: under a catch-all rule that confirms, the viewer's answer is the only question
    Given the user's rule for "*" is confirm
    And the user opened "prices.html" in the viewer
    And the user allowed "data.example.com" this time
    When the page reads "http://data.example.com/prices.json"
    Then the page receives 200 "application/json" with '{"eur": 1.08}'
    And the thread asked the user nothing about the request

  Scenario: a page decides on its conversation's rules, as the core does
    Given the user said not to ask again about "data.example.com" from "prices.html"
    And the conversation "chat-1" has its own rule confirming "artifact.fetch"
    And the user opened "prices.html" in the viewer again
    When the page reads "http://data.example.com/prices.json"
    Then the page is refused with "artifact.fetch_refused", the viewer asking the user about "data.example.com"
    And the viewer is not offered "don't ask again"
    And this opening of the page can read from no domain

  Scenario: a host with no registrable domain is never offered "don't ask again"
    Given the user opened "prices.html" in the viewer
    When the page reads "http://github.io/prices.json"
    Then the page is refused with "artifact.fetch_refused", the viewer asking the user about "github.io"
    And the viewer is offered no domain to allow for good

  Scenario Outline: an internationalised host, <host>, is asked about and saved in punycode
    Given the user opened "prices.html" in the viewer
    And the page was refused "http://<host>/prices.json", the viewer asking the user about "<ascii>" of the domain "<domain>"
    When the user allows "<host>" and is not to be asked again
    Then the user's permissions allow "artifact.fetch" within the domains "<domain>"

    Examples:
      | host               | ascii                   | domain                |
      | data.evil.公司.cn    | data.evil.xn--55qx5d.cn | evil.xn--55qx5d.cn    |
      | data.еxample.com   | data.xn--xample-2of.com | xn--xample-2of.com    |

  Scenario: revoked in the viewer, the rule is gone and the next request asks
    Given the user said not to ask again about "data.example.com" from "prices.html"
    And the user opened "prices.html" in the viewer again
    When the user revokes "example.com" in the viewer
    Then the user's permissions hold no rule for "artifact.fetch"
    And this opening of the page can read from no domain
    And reading "http://data.example.com/prices.json" asks the user about "data.example.com"

  Scenario: the hosts pages remembered before are forgotten when Kleia opens its database
    Given a kleia.db in which a page remembered the host "data.example.com", as F7-5 left it
    When Kleia opens that kleia.db
    Then kleia.db keeps no table of the hosts pages remembered
