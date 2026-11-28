package main

import "testing"

func TestCompareSemanticVersions(t *testing.T) {
	tests := []struct {
		left, right string
		want        int
	}{
		{"1.10.0", "1.9.9", 1},
		{"1.2.3", "v1.2.3", 0},
		{"1.2.3-rc.2", "1.2.3-rc.10", -1},
		{"1.2.3-rc.1", "1.2.3-rc.alpha", -1},
		{"1.2.3-99999999999999999999", "1.2.3-100000000000000000000", -1},
		{"1.2.3-rc.1", "1.2.3", -1},
		{"1.2.3+build.2", "1.2.3+build.1", 0},
	}
	for _, test := range tests {
		got, err := compareSemanticVersions(test.left, test.right)
		if err != nil || got != test.want {
			t.Errorf("compareSemanticVersions(%q, %q) = %d, %v; want %d", test.left, test.right, got, err, test.want)
		}
	}
}

func TestNormalizeHiddifyReleaseVersion(t *testing.T) {
	got, err := normalizeReleaseVersion("v1.13.0.h5")
	if err != nil || got != "1.13.0-h.5" {
		t.Fatalf("normalizeReleaseVersion() = %q, %v", got, err)
	}
	if comparison, err := compareSemanticVersions(got, "1.13.0-h.4"); err != nil || comparison <= 0 {
		t.Fatalf("normalized Hiddify h5 does not compare after h4: %d, %v", comparison, err)
	}
}

func TestParseSemanticVersionRejectsInvalidVersions(t *testing.T) {
	for _, value := range []string{"", "1.2", "01.2.3", "1.2.3-01", "1.2.3+bad!"} {
		if _, err := parseSemanticVersion(value); err == nil {
			t.Errorf("parseSemanticVersion(%q) unexpectedly succeeded", value)
		}
	}
}
