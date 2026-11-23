package wails_test

// noErr returns the value of a call whose error the test does not expect: the
// gate is open, so every bound method answers.
func noErr[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
