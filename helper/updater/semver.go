package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var semverPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

type semanticVersion struct {
	major, minor, patch uint64
	prerelease          []string
}

func parseSemanticVersion(raw string) (semanticVersion, error) {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "v")
	match := semverPattern.FindStringSubmatch(raw)
	if match == nil {
		return semanticVersion{}, fmt.Errorf("invalid semantic version %q", raw)
	}
	parts := [3]uint64{}
	for i := range parts {
		value, err := strconv.ParseUint(match[i+1], 10, 64)
		if err != nil {
			return semanticVersion{}, fmt.Errorf("invalid semantic version %q: %w", raw, err)
		}
		parts[i] = value
	}
	version := semanticVersion{major: parts[0], minor: parts[1], patch: parts[2]}
	if match[4] != "" {
		version.prerelease = strings.Split(match[4], ".")
		for _, identifier := range version.prerelease {
			if len(identifier) > 1 && identifier[0] == '0' && allDigits(identifier) {
				return semanticVersion{}, fmt.Errorf("numeric prerelease identifier has a leading zero: %q", identifier)
			}
		}
	}
	return version, nil
}

func compareSemanticVersions(left, right string) (int, error) {
	a, err := parseSemanticVersion(left)
	if err != nil {
		return 0, err
	}
	b, err := parseSemanticVersion(right)
	if err != nil {
		return 0, err
	}
	switch {
	case a.major != b.major:
		return compareUint(a.major, b.major), nil
	case a.minor != b.minor:
		return compareUint(a.minor, b.minor), nil
	case a.patch != b.patch:
		return compareUint(a.patch, b.patch), nil
	}
	if len(a.prerelease) == 0 && len(b.prerelease) > 0 {
		return 1, nil
	}
	if len(a.prerelease) > 0 && len(b.prerelease) == 0 {
		return -1, nil
	}
	for i := 0; i < len(a.prerelease) && i < len(b.prerelease); i++ {
		leftID, rightID := a.prerelease[i], b.prerelease[i]
		if leftID == rightID {
			continue
		}
		leftNumeric := allDigits(leftID)
		rightNumeric := allDigits(rightID)
		switch {
		case leftNumeric && rightNumeric:
			if len(leftID) != len(rightID) {
				if len(leftID) < len(rightID) {
					return -1, nil
				}
				return 1, nil
			}
			if leftID < rightID {
				return -1, nil
			}
			return 1, nil
		case leftNumeric:
			return -1, nil
		case rightNumeric:
			return 1, nil
		case leftID < rightID:
			return -1, nil
		default:
			return 1, nil
		}
	}
	switch {
	case len(a.prerelease) < len(b.prerelease):
		return -1, nil
	case len(a.prerelease) > len(b.prerelease):
		return 1, nil
	default:
		return 0, nil
	}
}

func normalizeReleaseVersion(raw string) (string, error) {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if _, err := parseSemanticVersion(raw); err == nil {
		return raw, nil
	}
	// Hiddify tags use vMAJOR.MINOR.PATCH.hN; expose the channel as a
	// SemVer prerelease so successive h-releases compare numerically.
	const marker = ".h"
	if index := strings.LastIndex(raw, marker); index > 0 {
		candidate := raw[:index] + "-h." + raw[index+len(marker):]
		if _, err := parseSemanticVersion(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("release version %q is not SemVer", raw)
}

func allDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func compareUint(a, b uint64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}
