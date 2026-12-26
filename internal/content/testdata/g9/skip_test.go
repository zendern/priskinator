package a

import "testing"

func TestA(t *testing.T) {
	t.Skip("fires")
	t.Skipf("fires %d", 1)
	t.SkipNow()
	msg := "t.Skip( inside a string does not fire"
	t.Log(msg)
	t.Run("sub", func(t *testing.T) {})
}
