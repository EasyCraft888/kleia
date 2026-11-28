# language: en
@E38-11 @network
Feature: Qdrant knowledge index against a real server
  The other Qdrant scenarios and TestKnowledgeIndexContractOnQdrant talk to a
  fake Qdrant server. This one checks that the fake answers as a real one: it
  runs the scenarios of index.feature against the Qdrant server of
  KLEIA_QDRANT_URL, its gRPC address (http://127.0.0.1:6334 for a Qdrant
  started apart with docker run -p 127.0.0.1:6334:6334
  qdrant/qdrant:v1.20.2).

  Scenario: the shared contract holds against a real Qdrant server
    Run with -godog.tags=@network, KLEIA_QDRANT_URL and, for a server with
    a key, KLEIA_QDRANT_API_KEY. Each scenario works in a collection of its
    own, deleted afterwards.
    Given the real Qdrant server of KLEIA_QDRANT_URL
    When the scenarios of index.feature are run against it
    Then every scenario of index.feature passes
