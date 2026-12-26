package a

func f() error {
	x := 1 //nolint:errcheck // fires
	//lint:ignore SA4006 fires
	s := "//nolint inside a string does not fire"
	// a plain comment that mentions nolint does not fire
	_, _ = x, s
	return nil
}
