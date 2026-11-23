package acceptance_test

// noErr returns the value of a bound method whose error the step does not
// expect: the services of these scenarios are not locked.
func noErr[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
