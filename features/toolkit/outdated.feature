# language: en
@E45-6
Feature: An outdated Kleia toolkit gateway
  This version of Kleia needs a revision of the toolkit's API
  (kleia.toolkit.v1, ADR 0084). Before its first capability call on a
  connection, the desktop asks the gateway Toolkit.Info, without the key.
  A gateway whose API revision is below the one Kleia needs is
  settings.toolkit_outdated {id: kleia_toolkit, required, found}, and the
  capability call is not sent. Only a passing revision is kept, for the
  connection: a gateway upgraded at the same address passes at the next
  call, without restarting Kleia. A higher revision is accepted. A current
  gateway with no upstream for a capability stays
  settings.provider_unsupported.

  The section's state is "outdated", after "unreachable" and before
  "unauthorized", with the gateway's version and the revision Kleia needs.

  The scenarios drive the Wails service of the section on a real
  configuration file. The old toolkit is a fake gateway on an in-memory gRPC
  listener that serves only Toolkit.Info and grpc.health.v1, and records
  every call it receives; the current one is the real gateway.

  Background:
    Given the toolkit settings over a configuration file, the clock reading "2026-11-26T09:00:00Z"

  Scenario: an outdated toolkit is reported, not called
    Given an old Kleia toolkit of API revision 0 is the toolkit address
    And the semantic search embeds with the toolkit, with 8 dimensions
    When the user tests the toolkit embedder of the settings
    Then that test fails with the code "settings.toolkit_outdated", requiring the revision "1" and finding "0"
    When Kleia embeds a text through the embedder of the settings
    Then the embedding fails with the code "settings.toolkit_outdated" for "kleia_toolkit"
    And the old toolkit received only "kleia.toolkit.v1.Toolkit/Info" calls, without credential

  Scenario: an outdated toolkit is reported to the semantic index, not called
    Given an old Kleia toolkit of API revision 0 is the toolkit address
    When Kleia tests the toolkit's index of the settings
    Then that test fails with the code "settings.toolkit_outdated", requiring the revision "1" and finding "0"
    And the old toolkit received only "kleia.toolkit.v1.Toolkit/Info" calls, without credential

  Scenario: the section shows an outdated toolkit, its version and the revision Kleia needs
    Given an old Kleia toolkit of API revision 0 is the toolkit address
    When the section asks whether the toolkit answers
    Then the toolkit state is "outdated", for the version "0.0.0-old" and the revision 1

  Scenario: a toolkit of a later API revision is ready
    Given an old Kleia toolkit of API revision 2 is the toolkit address
    When the section asks whether the toolkit answers
    Then the toolkit state is "ready"

  Scenario: a current gateway with no embeddings upstream is unsupported, not outdated
    Given a fake Kleia gateway answering grpc.health.v1 is the toolkit address
    And the semantic search embeds with the toolkit, with 8 dimensions
    When the user tests the toolkit embedder of the settings
    Then that test fails with the code "settings.provider_unsupported"
    When the section asks whether the toolkit answers
    Then the toolkit state is "ready"

  Scenario: a toolkit upgraded at the same address passes without restarting Kleia
    Given an old Kleia toolkit of API revision 0 is the toolkit address
    And the semantic search embeds with the toolkit, with 8 dimensions
    When Kleia embeds a text through the embedder of the settings
    Then the embedding fails with the code "settings.toolkit_outdated" for "kleia_toolkit"
    When the old toolkit is upgraded to the current gateway at the same address, serving vectors of 8 values
    And Kleia embeds a text through the embedder of the settings
    Then the embedding succeeds
