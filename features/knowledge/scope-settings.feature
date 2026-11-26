# language: en
@E23-3
Feature: Search scopes in the configuration: the settings service and the file
  The "Semantic search" section edits the scopes through the knowledge
  service: every change is saved to the configuration file and starts an
  indexing pass. The default scope cannot be deleted. The service and the
  configuration file refuse a wrong scope with an error code, never with
  text.

  Background:
    Given the settings declare the providers "openai" (remote) and "lmstudio" (local)

  Scenario: every change of a scope is saved and starts a pass
    When the user creates the scope "Work"
    And the user adds the folder "Projects" to the scope "Work"
    And the user renames the scope "Work" to "Office"
    Then the configuration file has the scopes "Default" (default) and "Office", "Office" holding "Projects"
    And an indexing pass was asked 3 times
    When the user deletes the scope "Office" in the settings
    Then the configuration file has only the scope "Default" (default)
    And an indexing pass was asked 4 times

  Scenario: the default scope cannot be deleted
    When the user deletes the scope "Default" in the settings
    Then the change is refused with the code "knowledge.default_scope_locked"
    And no indexing pass was asked
    And the configuration file has only the scope "Default" (default)

  Scenario Outline: a wrong scope is refused with the code <code>
    When the user makes the wrong scope change <change>
    Then the change is refused with the code "<code>"
    And no indexing pass was asked

    Examples:
      | change                        | code                           |
      | a scope with no name          | knowledge.invalid_scope_name   |
      | a source in an unknown scope  | knowledge.scope_not_found      |
      | a relative path in a scope    | knowledge.invalid_source       |

  @E24-3
  Scenario: an email source added on an account the settings do not declare is refused
    When the user adds the mail of the account "gone" to the scope "Default"
    Then the change is refused with the code "knowledge.unknown_account"
    And no indexing pass was asked
    And the configuration file has only the scope "Default" (default)

  @E24-3
  Scenario: a scope already holding the mail of a removed account is still saved
    Given the configuration file holds, in the scope "Default", the mail of the account "gone", which the settings no longer declare
    When the user renames the scope "Default" to "Everything"
    Then the configuration file has only the scope "Everything" (default)
    And the scope "Everything" still holds the mail of the account "gone"
    And an indexing pass was asked 1 time

  Scenario Outline: a configuration file with <problem> is refused with the code <code>
    When Kleia reads a configuration file whose knowledge section is <yaml>
    Then the configuration is refused with the code "<code>"

    Examples:
      | problem                    | yaml                                                                                                  | code                            |
      | a relative legacy source   | {sources: [notes]}                                                                                    | knowledge.invalid_source        |
      | no default scope           | {scopes: [{id: a, name: A}]}                                                                          | knowledge.default_scope_missing |
      | two scopes with one id     | {default_scope: a, scopes: [{id: a, name: A}, {id: a, name: B}]}                                      | knowledge.invalid_scope         |
      | a scope with no name       | {default_scope: a, scopes: [{id: a, name: ''}]}                                                       | knowledge.invalid_scope_name    |
      | a source of unknown kind   | {default_scope: a, scopes: [{id: a, name: A, sources: [{kind: fax, ref: x}]}]}                        | knowledge.unknown_kind          |
      | an email with no account   | {default_scope: a, scopes: [{id: a, name: A, sources: [{kind: email}]}]}                              | knowledge.invalid_source_ref    |
      | a rule the kind refuses    | {default_scope: a, scopes: [{id: a, name: A, sources: [{kind: memory, exclude: [{dimension: sender, value: x}]}]}]} | knowledge.invalid_rule |
      | a since that is no date    | {default_scope: a, scopes: [{id: a, name: A, sources: [{kind: conversation, include: [{dimension: since, value: soon}]}]}]} | knowledge.invalid_rule_value |

    @E24-3
    Examples: the rules of an email source
      | problem                        | yaml                                                                                                                                  | code                         |
      | a malformed sender address     | {default_scope: a, scopes: [{id: a, name: A, sources: [{kind: email, ref: work, exclude: [{dimension: sender, value: 'bob@'}]}]}]}            | knowledge.invalid_rule_value |
      | a malformed sender domain      | {default_scope: a, scopes: [{id: a, name: A, sources: [{kind: email, ref: work, include: [{dimension: sender, value: '@not a domain'}]}]}]}   | knowledge.invalid_rule_value |
      | an empty folder                | {default_scope: a, scopes: [{id: a, name: A, sources: [{kind: email, ref: work, include: [{dimension: folder, value: ''}]}]}]}               | knowledge.invalid_rule_value |
      | an email since that is no date | {default_scope: a, scopes: [{id: a, name: A, sources: [{kind: email, ref: work, include: [{dimension: since, value: '2026-13-01'}]}]}]}      | knowledge.invalid_rule_value |

  @E24-3
  Scenario: every rule of an email source is read, even for an account the file does not declare
    When Kleia reads a configuration file whose knowledge section is {default_scope: a, scopes: [{id: a, name: A, sources: [{kind: email, ref: gone, include: [{dimension: folder, value: INBOX}, {dimension: since, value: '2026-01-01'}, {dimension: sender, value: 'ana@example.test'}, {dimension: sender, value: '@example.test'}], exclude: [{dimension: folder, value: Spam}, {dimension: sender, value: '@news.example'}]}]}]}
    Then the configuration is read without a problem
