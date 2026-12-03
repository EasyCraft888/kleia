# language: en
@F7-12
Feature: Domain rules in Settings › Permissions
  A rule on artifact.fetch may be bounded by domains, the kind the viewer's
  "don’t ask again" saves. Settings › Permissions shows its domains, lets
  the user revoke one or add one like any other kind of constraint, and
  shows the code Kleia refuses a public suffix with (ADR 0079, ADR 0088).

  Scenario: a domain rule shows its domains
    Given the rule "artifact.fetch" set to "auto" within the domains "example.com" and "example.org"
    When I open the constraints of "artifact.fetch"
    Then the constraints offer "Domains" only
    And the domains "example.com" and "example.org" are listed

  Scenario: revoking a domain saves the rule without it
    Given the rule "artifact.fetch" set to "auto" within the domains "example.com" and "example.org"
    And I opened the constraints of "artifact.fetch"
    When I remove "example.com"
    Then the rule "artifact.fetch" is saved with the domains "example.org"

  Scenario: a public suffix is refused with its message
    Given the rule "artifact.fetch" set to "auto" within the domains "example.com" and "example.org"
    And the backend refuses the domain "co.uk" with the code "permissions.domain_public_suffix"
    And I opened the constraints of "artifact.fetch"
    When I add the domain "co.uk"
    Then an error naming "co.uk" is shown
