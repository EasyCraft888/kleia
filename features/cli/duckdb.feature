# language: en
Feature: Data queries with DuckDB
  With the duckdb module enabled, the assistant computes over a whole
  spreadsheet or data file (CSV, Parquet, JSON, Excel) with SQL, instead of
  reading its first rows. The model gives its SQL and the exact files it
  reads; Kleia checks each file in the allowed folders, builds the command
  line itself and runs DuckDB in memory, without a database file. Before
  the model's SQL, a prelude locks DuckDB: it may read only the declared
  files, never reach the network, never install or load an extension by
  itself, and its settings can no longer change. The model's SQL is
  wrapped in query(), which runs a single SELECT and nothing else, and
  DuckDB stops at the first error, so a prelude that fails runs nothing.
  A query only reads: it runs on its own, and what DuckDB prints is
  external content, as CSV, cut past a size the model is told about.

  The fake DuckDB of these scenarios answers its version (1.4.1 unless a
  scenario says otherwise) and a canned result; what the real DuckDB
  refuses is checked against the real binary, in the module's own tests.

  Background:
    Given the program "duckdb" is installed
    And the duckdb module is on
    And the allowed folder holds the file "sales.csv"

  @E13-8
  Scenario: the total of a column by month over the whole spreadsheet
    Given DuckDB answers:
      """
      month,total
      2026-01,1250.00
      2026-02,980.50
      """
    When the model queries over ["sales.csv"]:
      """
      SELECT strftime(date, '%Y-%m') AS month, sum(amount) AS total FROM read_csv('<allowed>/sales.csv') GROUP BY month ORDER BY month
      """
    Then the program call succeeds
    And no confirmation was asked for the program
    And DuckDB was asked its version once
    And DuckDB ran in memory, stopping at the first error, printing CSV, with an empty init file outside the allowed folder
    And DuckDB was locked before the query by:
      """
      SET autoinstall_known_extensions=false
      SET autoload_known_extensions=false
      SET allowed_paths=['sales.csv', '<allowed>/sales.csv']
      SET temp_directory='<call temp>/spill'
      SET enable_external_access=false
      SET lock_configuration=true
      """
    And DuckDB ran the query:
      """
      SELECT * FROM query('SELECT strftime(date, ''%Y-%m'') AS month, sum(amount) AS total FROM read_csv(''<allowed>/sales.csv'') GROUP BY month ORDER BY month')
      """
    And the model receives "2026-02,980.50" from the program
    And the program's output is marked untrusted

  @E13-8
  Scenario: DuckDB may read only the files the call declares
    Given the allowed folder holds the file "budget.csv"
    When the model queries "SELECT * FROM 'sales.csv' JOIN 'budget.csv' USING (month)" over ["sales.csv"]
    Then DuckDB was locked before the query by:
      """
      SET autoinstall_known_extensions=false
      SET autoload_known_extensions=false
      SET allowed_paths=['sales.csv', '<allowed>/sales.csv']
      SET temp_directory='<call temp>/spill'
      SET enable_external_access=false
      SET lock_configuration=true
      """

  @E13-8
  Scenario Outline: a declared file outside the allowed folders or in a protected zone is refused before anything runs
    Given the application keeps its data in "Kleia" of the allowed folder
    And the allowed folder holds the file "Kleia/usage.csv"
    When the model queries "SELECT count(*) FROM read_csv('x')" over <files>
    Then the program call ends with "invalid_args" and the code "<code>"
    And "duckdb" never ran

    Examples:
      | files                                  | code                  |
      | ["<outside>/secret.csv"]               | files.outside_folders |
      | ["sales.csv", "<outside>/secret.csv"]  | files.outside_folders |
      | ["../secret.csv"]                      | files.outside_folders |
      | ["Kleia/usage.csv"]                    | files.protected_zone  |

  @E13-8
  Scenario Outline: a folder or a glob is not a file, and is refused before anything runs
    Given the allowed folder holds the file "reports/q1.csv"
    When the model queries "SELECT count(*) FROM read_csv('x')" over <files>
    Then the program call ends with "invalid_args"
    And "duckdb" never ran

    Examples:
      | files               |
      | ["reports"]         |
      | ["*.csv"]           |
      | ["reports/*.csv"]   |
      | ["reports/q?.csv"]  |

  @E13-8
  Scenario: a query that declares no file is refused before anything runs
    When the model queries "SELECT 42" over []
    Then the program call ends with "invalid_args" and the code "duckdb.no_file"
    And "duckdb" never ran

  @E13-8
  Scenario: a DuckDB too old for the lock runs no query
    Given the installed DuckDB is version "1.1.3"
    When the model queries "SELECT count(*) FROM read_csv('<allowed>/sales.csv')" over ["sales.csv"]
    Then the program call ends with "failed" and the code "duckdb.version_unsupported"
    And the error says the version "1.1.3" was found, with the minimum it needs
    And DuckDB was only asked its version

  @E13-8
  Scenario: an Excel file loads the excel extension in the lock, after the files and before the network is cut
    Given the allowed folder holds the file "budget.xlsx"
    When the model queries "SELECT * FROM read_xlsx('<allowed>/budget.xlsx') LIMIT 10" over ["budget.xlsx"]
    Then the program call succeeds
    And DuckDB was locked before the query by:
      """
      SET autoinstall_known_extensions=false
      SET autoload_known_extensions=false
      SET allowed_paths=['budget.xlsx', '<allowed>/budget.xlsx']
      LOAD excel
      SET temp_directory='<call temp>/spill'
      SET enable_external_access=false
      SET lock_configuration=true
      """

  @E13-8
  Scenario: an Excel file without the excel extension installed is a code naming it
    Given the allowed folder holds the file "budget.xlsx"
    And the DuckDB extension "excel" is not installed
    When the model queries "SELECT * FROM read_xlsx('<allowed>/budget.xlsx') LIMIT 10" over ["budget.xlsx"]
    Then the program call ends with "failed" and the code "duckdb.extension_missing"
    And the error names the extension "excel"

  @E13-8
  Scenario: a result longer than the cap is cut, and the model is told
    Given DuckDB answers a result of 100 KiB
    When the model queries "SELECT * FROM read_csv('<allowed>/sales.csv')" over ["sales.csv"]
    Then the program call succeeds
    And the model's result ends with "[The output was longer and was cut.]"

  @E13-8
  Scenario: DuckDB not installed is a code the interface turns into "install it"
    Given the program "duckdb" is not installed
    When the model queries "SELECT 42" over ["sales.csv"]
    Then the program call ends with "failed" and the code "cli.binary_missing" for the program "duckdb"
