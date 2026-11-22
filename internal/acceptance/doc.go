// Package acceptance runs the Gherkin acceptance scenarios of features/ with
// godog (see ADR 0007). The steps, in the _test.go files, drive the core
// through the ports and reuse the doubles of the test packages (commandtest,
// llmtest…).
//
//	go test ./internal/acceptance/                       # all scenarios
//	go test ./internal/acceptance/ -godog.tags=@E2-5     # one ticket
//	go test ./internal/acceptance/ -v                    # detailed output
package acceptance
