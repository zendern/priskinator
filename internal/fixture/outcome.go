package fixture

// Outcome is how one fixture did.
type Outcome struct {
	Name string
	// Path is the file the fixture was loaded from.
	Path string
	// Problems has one message per expectation that was not met. The fixture
	// passed when there are none.
	Problems []string
}

// Passed reports whether every expectation was met.
func (o Outcome) Passed() bool { return len(o.Problems) == 0 }
