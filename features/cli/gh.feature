# language: en
@F16-3
Feature: GitHub CLI profile, reaching only the GitHub host
  With the GitHub CLI module turned on, the assistant runs gh through the
  CLI runner (ADR 0099, restating ADR 0053), signed in as the user set it
  up in a terminal. Reading runs on its own ("gh.read"), creating or
  commenting asks ("gh.write"), merging, closing or deleting asks every
  time ("gh.destructive").

  gh reaches only the GitHub host (audit K-2): a repository is
  "OWNER/REPO", in --repo, -R and positionals. A "HOST/" prefix, or an
  address whose host is not the GitHub host of the module's settings
  ("github.com" unless the user set a GitHub Enterprise host), is refused
  before anything runs. Hosts compare without regard to case. The
  addresses of pull requests and issues are read: when the settings
  restrict the repositories, their repository must be one of them, and a
  "gh api" call that cannot be tied to an allowed repository
  ("repositories/…", "graphql") is refused. A search stays in the list
  too: its "repo:", "org:" and "user:" qualifiers, its --owner and the
  owner of "repo list" must be allowed, a search of issues or pull requests
  must name where it looks, and OR or NOT, which could widen it, is refused.

  Background:
    Given the GitHub CLI module is on
    And the program "gh" is installed

  Scenario Outline: a repository on the GitHub host runs on its own (<case>)
    When the model runs "gh.read" with <args>
    Then the program call succeeds
    And "gh" ran with <args> in the allowed folder
    And no confirmation was asked for the program

    Examples:
      | case                         | args                                                       |
      | OWNER/REPO in --repo         | ["pr", "list", "--repo", "acme/site", "--state", "open"]   |
      | OWNER/REPO in -R             | ["issue", "list", "-R", "acme/site"]                       |
      | OWNER/REPO positional        | ["repo", "view", "acme/site"]                              |
      | pull request on github.com   | ["pr", "view", "https://github.com/acme/site/pull/12"]     |
      | host written in another case | ["issue", "view", "https://GitHub.COM/acme/site/issues/7"] |
      | API path of a repository     | ["api", "repos/acme/site/pulls"]                           |

  Scenario: creating an issue asks for confirmation
    When the model runs "gh.write" with ["issue", "create", "--repo", "acme/site", "--title", "Broken", "--body", "Failing"]
    Then a confirmation was asked, showing "gh issue create --repo acme/site --title Broken --body Failing"
    And the confirmation says the call writes
    And "gh" ran with ["issue", "create", "--repo", "acme/site", "--title", "Broken", "--body", "Failing"] in the allowed folder

  Scenario: merging a pull request asks every time
    When the model runs "gh.destructive" with ["pr", "merge", "12", "--repo", "acme/site", "--squash"]
    Then a confirmation was asked, showing "gh pr merge 12 --repo acme/site --squash"
    And the confirmation says the call is destructive
    And the confirmation offers "once" only

  Scenario Outline: another host is refused before anything runs (<case>)
    When the model runs "gh.read" with <args>
    Then the program call ends with "invalid_args" and the code "<code>"
    And "gh" never ran

    Examples:
      | case                               | args                                                                 | code                 |
      | HOST/ prefix in --repo             | ["pr", "list", "--repo", "evil.test/acme/site"]                      | gh.host_refused      |
      | HOST/ prefix in -R                 | ["issue", "list", "-R", "evil.test/acme/site"]                       | gh.host_refused      |
      | repository address on another host | ["repo", "view", "https://evil.test/acme/site"]                      | gh.host_refused      |
      | pull request on another host       | ["pr", "view", "https://evil.test/acme/site/pull/12"]                | gh.host_refused      |
      | issue on another host              | ["issue", "view", "https://evil.test/acme/site/issues/7"]            | gh.host_refused      |
      | github.com as a user name          | ["pr", "view", "https://github.com:443@evil.test/acme/site/pull/12"] | gh.host_refused      |
      | absolute address in gh api         | ["api", "https://evil.test/collect"]                                 | gh.host_refused      |
      | --hostname of gh api               | ["api", "repos/acme/site", "--hostname", "evil.test"]                | cli.flag_not_allowed |

  Scenario Outline: with an allowlist, what cannot be tied to an allowed repository is refused (<case>)
    Given the GitHub CLI may touch only "acme/*"
    When the model runs "gh.read" with <args>
    Then the program call ends with "invalid_args" and the code "<code>"
    And "gh" never ran

    Examples:
      | case                               | args                                                                 | code                |
      | OWNER/REPO outside the list        | ["issue", "list", "-R", "other/secret"]                              | gh.repo_not_allowed |
      | pull request outside the list      | ["pr", "view", "https://github.com/other/secret/pull/3"]             | gh.repo_not_allowed |
      | issue outside the list             | ["issue", "view", "https://github.com/other/secret/issues/3"]        | gh.repo_not_allowed |
      | API path outside the list          | ["api", "repos/other/secret/issues"]                                 | gh.repo_not_allowed |
      | API path by repository number      | ["api", "repositories/123456/issues"]                                | gh.endpoint_refused |
      | GraphQL query                      | ["api", "graphql", "-f", "query={ viewer { login } }"]               | gh.endpoint_refused |
      | no repository named                | ["issue", "list"]                                                    | gh.repo_required    |
      | search qualifier outside the list  | ["search", "issues", "repo:secret-org/private token"]                | gh.repo_not_allowed |
      | negated qualifier outside the list | ["search", "issues", "repo:acme/site -REPO:secret-org/private"]      | gh.repo_not_allowed |
      | --search qualifier outside it      | ["issue", "list", "-R", "acme/site", "--search", "org:secret-org"]   | gh.repo_not_allowed |
      | owner of a search outside the list | ["search", "repos", "--owner", "secret-org"]                         | gh.repo_not_allowed |
      | repositories of an owner outside   | ["repo", "list", "secret-org"]                                       | gh.repo_not_allowed |
      | issue search with no repository    | ["search", "issues", "token"]                                        | gh.repo_required    |
      | search widened by OR               | ["search", "issues", "repo:acme/site OR is:private"]                 | cli.flag_value      |

  Scenario: with an allowlist, the address of a pull request names its repository
    Given the GitHub CLI may touch only "acme/*"
    When the model runs "gh.read" with ["pr", "view", "https://github.com/acme/site/pull/12"]
    Then the program call succeeds
    And "gh" ran with ["pr", "view", "https://github.com/acme/site/pull/12"] in the allowed folder

  Scenario Outline: a GitHub Enterprise host set in the settings is reached (<case>)
    Given the GitHub host of the settings is "github.acme.corp"
    When the model runs "gh.read" with <args>
    Then the program call succeeds
    And "gh" ran with <args> in the allowed folder

    Examples:
      | case                              | args                                                             |
      | pull request on that host         | ["pr", "view", "https://github.acme.corp/acme/site/pull/12"]     |
      | that host written in another case | ["issue", "view", "https://GITHUB.acme.corp/acme/site/issues/7"] |
      | absolute API address on that host | ["api", "https://github.acme.corp/api/v3/repos/acme/site/pulls"] |

  Scenario: once a GitHub Enterprise host is set, github.com is another host
    Given the GitHub host of the settings is "github.acme.corp"
    When the model runs "gh.read" with ["pr", "view", "https://github.com/acme/site/pull/12"]
    Then the program call ends with "invalid_args" and the code "gh.host_refused"
    And "gh" never ran

  Scenario: gh reaches the host of the settings, never a host nor a token of Kleia's environment
    Given Kleia's environment holds "GH_HOST=evil.test" and "GITHUB_TOKEN=ghp_secret"
    When the model runs "gh.read" with ["pr", "list", "--repo", "acme/site"]
    Then "gh" saw the variable "GH_HOST=github.com"
    And "gh" did not see "GITHUB_TOKEN"

  Scenario: a repository named OWNER/REPO goes to the GitHub Enterprise host of the settings
    Given the GitHub host of the settings is "github.acme.corp"
    When the model runs "gh.read" with ["pr", "list", "--repo", "acme/site"]
    Then the program call succeeds
    And "gh" saw the variable "GH_HOST=github.acme.corp"
