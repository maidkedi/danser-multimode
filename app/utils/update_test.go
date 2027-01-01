package utils

import "testing"

func TestTransformVersionOrdering(t *testing.T) {
	ordered := []string{
		"0.1.0-alpha.1",
		"v0.1.0-alpha.2",
		"v0.1.0-alpha.3",
		"v0.1.0-alpha.4",
		"v0.1.0-beta.1",
		"v0.1.0-rc.1",
		"v0.1.0",
		"v0.1.1-alpha.1",
		"v0.2.0",
		"1.0.0",
	}

	for i := 1; i < len(ordered); i++ {
		a := TransformVersion(ordered[i-1])
		b := TransformVersion(ordered[i])
		if a >= b {
			t.Fatalf("expected %s (%d) < %s (%d)", ordered[i-1], a, ordered[i], b)
		}
	}
}
