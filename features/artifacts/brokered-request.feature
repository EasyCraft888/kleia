# language: en
@F7-5
Feature: A page reads data through a brokered request
  The viewer has no network: a page that shows live data asks Kleia, one GET
  over http or https at a time, and Kleia answers it with the response or a
  stable error code. The request runs as artifact.fetch through the security
  core, in the page's conversation, journaled with its host, status and size,
  never its body, and is never offered to the model. Kleia attaches no stored
  credential nor cookie. The first request to a host asks the user in the
  viewer; an approval for the page is bound to the page's content hash, and a
  page of contaminated or unknown origin never has one remembered. Addresses
  of the machine or its local network are refused, through a redirect or a
  name that resolves to one too, and a response, its duration and the
  requests of one opening are capped (ADR 0088, "A page reads data through a
  brokered request").

  Background:
    Given the user allowed the folder "Projects"
    And the artifacts folder is "Documents/Kleia", which does not exist yet
    And the model created the page "prices.html" with "<script>show()</script>" in the conversation "chat-1"
    And the site "data.example.com" answers "/prices.json" with '{"eur": 1.08}' as "application/json"

  Scenario: an allowed host is read, and the journal keeps its host, status and size, never the body
    Given the user opened "prices.html" in the viewer
    And the user allowed "data.example.com" this time
    When the page reads "http://data.example.com/prices.json"
    Then the page receives 200 "application/json" with '{"eur": 1.08}'
    And the site received 1 GET of "/prices.json", with no Authorization nor Cookie header
    And the journal keeps for "artifact.fetch", in the conversation "chat-1", the host "data.example.com", the status 200 and the size 13
    And the artifacts journal holds no "1.08"
    And the thread asked the user nothing about the request

  Scenario: a cookie the site set is never sent back
    Given the site "data.example.com" sets the cookie "session=s3cr3t"
    And the user opened "prices.html" in the viewer
    And the user allowed "data.example.com" this time
    And the page read "http://data.example.com/prices.json"
    When the page reads "http://data.example.com/prices.json"
    Then the page receives 200 "application/json" with '{"eur": 1.08}'
    And the site received 2 GETs of "/prices.json", with no Authorization nor Cookie header

  Scenario Outline: an address that is not http or https is refused, and nothing is sent
    Given the user opened "prices.html" in the viewer
    When the page reads "<address>"
    Then the page is refused with "artifact.fetch_invalid_url"
    And the site received nothing

    Examples:
      | address                               |
      | ftp://data.example.com/prices.json    |
      | file:///etc/passwd                    |
      | data:text/plain,hello                 |

  Scenario: a host the user has not allowed is refused until they answer, and nothing is sent
    Given the user opened "prices.html" in the viewer
    When the page reads "http://data.example.com/prices.json"
    Then the page is refused with "artifact.fetch_refused", the viewer asking the user about "data.example.com"
    And the site received nothing

  Scenario: a host allowed for the page is read in a later opening without asking again
    Given the user opened "prices.html" in the viewer
    And the user allowed "data.example.com" for the page
    And the user opened "prices.html" in the viewer again
    When the page reads "http://data.example.com/prices.json"
    Then the page receives 200 "application/json" with '{"eur": 1.08}'
    And the page "prices.html" can read from "data.example.com"

  Scenario: a page changed since the approval asks again
    Given the user opened "prices.html" in the viewer
    And the user allowed "data.example.com" for the page
    And the model since rewrote the page "prices.html" with "<script>show(2)</script>"
    And the user opened "prices.html" in the viewer again
    When the page reads "http://data.example.com/prices.json"
    Then the page is refused with "artifact.fetch_refused", the viewer asking the user about "data.example.com"
    And the page "prices.html" can read from no host

  Scenario: revoked, a host is asked about again
    Given the user opened "prices.html" in the viewer
    And the user allowed "data.example.com" for the page
    And the user revoked "data.example.com" for the page "prices.html"
    And the user opened "prices.html" in the viewer again
    When the page reads "http://data.example.com/prices.json"
    Then the page is refused with "artifact.fetch_refused", the viewer asking the user about "data.example.com"

  Scenario Outline: the approval of a page <origin> is never remembered
    Given the page "feed.html" <origin>
    And the user opened "feed.html" in the viewer
    When the user allows "data.example.com" for the page
    Then the viewer was told the page is of <kind> origin
    And the page "feed.html" can read from no host
    And once "feed.html" is opened again, reading "http://data.example.com/prices.json" asks the user about "data.example.com"

    Examples:
      | origin                                | kind         |
      | made in a contaminated conversation   | contaminated |
      | edited outside Kleia since it was made | unknown      |
      | Kleia keeps no record of              | unknown      |

  Scenario: a page of a contaminated conversation reads a host allowed this time, with no confirmation in the thread
    Given the page "feed.html" made in a contaminated conversation
    And the user opened "feed.html" in the viewer
    And the user allowed "data.example.com" this time
    When the page reads "http://data.example.com/prices.json"
    Then the page receives 200 "application/json" with '{"eur": 1.08}'
    And the thread asked the user nothing about the request

  Scenario Outline: the machine and its local network are refused, <how>
    Given a service on the machine answers "/admin"
    And "/moved" on "data.example.com" redirects to "http://127.0.0.1/admin"
    And the name "intranet.example.com" resolves to "127.0.0.1"
    And the user opened "prices.html" in the viewer
    And the user allowed "<host>" this time
    When the page reads "<address>"
    Then the page is refused with "artifact.fetch_blocked"
    And the service on the machine was never reached

    Examples:
      | how                                 | host                 | address                            |
      | by its address                      | 127.0.0.1            | http://127.0.0.1/admin             |
      | by a private network address        | 192.168.1.1          | http://192.168.1.1/admin           |
      | through a redirect                  | data.example.com     | http://data.example.com/moved      |
      | through a name that resolves to it  | intranet.example.com | http://intranet.example.com/admin  |

  Scenario: a response over 5 MiB is refused
    Given the site "data.example.com" answers "/large.csv" with 5 MiB and one byte
    And the user opened "prices.html" in the viewer
    And the user allowed "data.example.com" this time
    When the page reads "http://data.example.com/large.csv"
    Then the page is refused with "artifact.fetch_too_large"

  Scenario: a response slower than the 20 seconds a request is allowed is refused
    Given the site "data.example.com" answers "/slow.json" only after the 20 seconds a request is allowed
    And the user opened "prices.html" in the viewer
    And the user allowed "data.example.com" this time
    When the page reads "http://data.example.com/slow.json"
    Then the page is refused with "artifact.fetch_timeout"

  Scenario: an opening makes 50 requests at most
    Given the user opened "prices.html" in the viewer
    And the user allowed "data.example.com" this time
    And the page read "http://data.example.com/prices.json" 50 times
    When the page reads "http://data.example.com/prices.json"
    Then the page is refused with "artifact.fetch_limit"
    And the site received 50 GETs of "/prices.json", with no Authorization nor Cookie header

  Scenario: a rule of the user that forbids artifact.fetch refuses every request
    Given the user's rule for "artifact.fetch" is forbidden
    And the user opened "prices.html" in the viewer
    And the user allowed "data.example.com" this time
    When the page reads "http://data.example.com/prices.json"
    Then the page is refused with "artifact.fetch_forbidden"
    And the site received nothing
