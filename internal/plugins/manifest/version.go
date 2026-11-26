package manifest

import (
	"errors"
	"strconv"
	"strings"
)

// version is a MAJOR.MINOR.PATCH version. A pre-release or build suffix is
// not supported: the range syntax is the simple one ADR 0074 states.
type version [3]int

// versionRange is a parsed dependency range: the lowest version it accepts
// and the first one it no longer accepts.
type versionRange struct {
	low, high version
}

var errBadVersion = errors.New("manifest: version is not MAJOR.MINOR.PATCH")

// maxPart caps each part of a version, so the bound a range computes
// (part + 1) cannot overflow.
const maxPart = 1_000_000_000

func parseVersion(s string) (version, error) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return version{}, errBadVersion
	}
	var v version
	for i, part := range parts {
		if !digits(part) || (len(part) > 1 && part[0] == '0') {
			return version{}, errBadVersion
		}
		n, err := strconv.Atoi(part)
		if err != nil || n > maxPart {
			return version{}, errBadVersion
		}
		v[i] = n
	}
	return v, nil
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (v version) less(o version) bool {
	for i := range v {
		if v[i] != o[i] {
			return v[i] < o[i]
		}
	}
	return false
}

// parseRange reads "X.Y.Z" (that version only), "~X.Y.Z" (same minor) or
// "^X.Y.Z" (same major, or same minor under 1.0.0, or same patch under
// 0.1.0), as npm reads them.
func parseRange(s string) (versionRange, error) {
	switch {
	case strings.HasPrefix(s, "^"):
		low, err := parseVersion(s[1:])
		if err != nil {
			return versionRange{}, err
		}
		switch {
		case low[0] > 0:
			return versionRange{low: low, high: version{low[0] + 1, 0, 0}}, nil
		case low[1] > 0:
			return versionRange{low: low, high: version{0, low[1] + 1, 0}}, nil
		default:
			return versionRange{low: low, high: version{0, 0, low[2] + 1}}, nil
		}
	case strings.HasPrefix(s, "~"):
		low, err := parseVersion(s[1:])
		if err != nil {
			return versionRange{}, err
		}
		return versionRange{low: low, high: version{low[0], low[1] + 1, 0}}, nil
	default:
		low, err := parseVersion(s)
		if err != nil {
			return versionRange{}, err
		}
		return versionRange{low: low, high: version{low[0], low[1], low[2] + 1}}, nil
	}
}

// Satisfies reports whether the version v is in the dependency range r. A
// range or a version that does not parse is never satisfied.
func Satisfies(r, v string) bool {
	parsed, err := parseRange(r)
	if err != nil {
		return false
	}
	got, err := parseVersion(v)
	if err != nil {
		return false
	}
	return !got.less(parsed.low) && got.less(parsed.high)
}
