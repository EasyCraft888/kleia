# language: en
@E20-4
Feature: Sandboxed local model in the settings
  The user points Kleia at a program and at a model file (GGUF). Kleia runs
  that model and it cannot open a connection of its own: its card has no
  address, no API key and no download. LM Studio and Ollama stay, labelled
  as not sandboxed.

  Background:
    Given the settings with the sandboxed provider "sandboxed" not configured, LM Studio and Ollama

  Scenario: the card offers two file choices and no address, key or download
    When I open the section "Providers and models"
    Then the card "Sandboxed local model" says "Kleia runs this model and it cannot open a connection of its own."
    And the card "Sandboxed local model" offers the fields "Program" and "Model file (GGUF)"
    And the card "Sandboxed local model" has no address, no API key and no download

  Scenario: the card is translated
    When the section "Fournisseurs et modèles" is shown in "fr"
    Then the card "Modèle local isolé" says "Kleia exécute ce modèle et il ne peut pas ouvrir de connexion de lui-même."
    And the card "Modèle local isolé" offers the fields "Programme" and "Fichier du modèle (GGUF)"

  Scenario: the two paths are saved together
    When I open the section "Providers and models"
    And I set the program of the sandboxed model to "/opt/llama/llama-server" and its model file to "/models/qwen3.gguf"
    Then the sandboxed model "sandboxed" is saved with the program "/opt/llama/llama-server" and the model file "/models/qwen3.gguf"

  Scenario: a refused path is shown from its code and nothing is kept
    Given the backend refuses the paths with the code "sandbox.model_protected"
    When I open the section "Providers and models"
    And I set the program of the sandboxed model to "/opt/llama/llama-server" and its model file to "/Users/me/.kleia/secrets.gguf"
    Then the error "The model file is in a protected folder and can’t be used." is shown

  Scenario: LM Studio and Ollama are labelled as not sandboxed
    When I open the section "Providers and models"
    Then the card "LM Studio" is labelled "Not sandboxed"
    And the card "Ollama" is labelled "Not sandboxed"
    And the card "Sandboxed local model" is not labelled "Not sandboxed"
