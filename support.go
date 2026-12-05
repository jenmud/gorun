package gorun

import (
	"fmt"
	"strconv"
	"strings"
)

// releaseMinimum is the oldest release of each distribution the catalog's tasks are written and
// tested for. Arch is rolling, so it has none. Raise a minimum here when a release goes end of
// life; Doctor and Lint follow this table.
var releaseMinimum = map[string]string{
	"ubuntu":    "22.04",
	"debian":    "12",
	"rhel":      "8",
	"rocky":     "8",
	"almalinux": "8",
	"ol":        "8",
	"centos":    "9", // CentOS Stream
	"fedora":    "40",
	"alpine":    "3.18",
}

// SupportedRelease says whether the catalog's tasks are written for a distribution release,
// given its /etc/os-release ID, VERSION_ID and ID_LIKE words. It returns the release's family,
// and when the release isn't supported, why not. A family is "" when the catalog has none.
func SupportedRelease(id, version string, likes ...string) (family string, ok bool, reason string) {
	family, known := DistroFamily(id, likes...)
	if !known {
		return "", false, fmt.Sprintf("%s isn't a distribution the catalog has tasks for", cmpOrName(id))
	}
	key := strings.ToLower(strings.TrimSpace(id))
	if family == FamilyArch {
		return family, true, "" // rolling: there is no release to be too old
	}
	min, ok := releaseMinimum[key]
	if !ok {
		return family, false, fmt.Sprintf("%s isn't a release the catalog is written for", cmpOrName(id))
	}
	if version == "" {
		return family, false, fmt.Sprintf("%s doesn't say which release it is", cmpOrName(id))
	}
	if compareReleases(version, min) < 0 {
		return family, false, fmt.Sprintf("%s %s is older than %s, the oldest the catalog supports", cmpOrName(id), version, min)
	}
	return family, true, ""
}

// releaseOrder is the order releases are listed in: each family's, from its most common release.
var releaseOrder = []string{"ubuntu", "debian", "rhel", "rocky", "almalinux", "ol", "centos", "fedora", "alpine"}

// supportedReleases describes the releases the catalog supports for a family, such as
// "Ubuntu 22.04 and newer, Debian 12 and newer", for messages.
func supportedReleases(family string) string {
	var parts []string
	for _, id := range releaseOrder {
		if f, ok := DistroFamily(id); ok && f == family {
			parts = append(parts, fmt.Sprintf("%s %s and newer", releaseName(id), releaseMinimum[id]))
		}
	}
	if len(parts) == 0 {
		return "a rolling release"
	}
	return strings.Join(parts, ", ")
}

// compareReleases orders two version strings part by part, as numbers: 22.04 is newer than 9.9
// and 3.20.1 newer than 3.18.
func compareReleases(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(as), len(bs)) {
		x, y := releasePart(as, i), releasePart(bs, i)
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
	}
	return 0
}

func releasePart(parts []string, i int) int {
	if i >= len(parts) {
		return 0
	}
	n, _ := strconv.Atoi(parts[i])
	return n
}

// releaseName is a distribution's name as people write it, for messages.
func releaseName(id string) string {
	names := map[string]string{"ubuntu": "Ubuntu", "debian": "Debian", "rhel": "RHEL", "rocky": "Rocky Linux",
		"almalinux": "AlmaLinux", "ol": "Oracle Linux", "centos": "CentOS Stream", "fedora": "Fedora", "alpine": "Alpine"}
	if n, ok := names[id]; ok {
		return n
	}
	return id
}

func cmpOrName(id string) string {
	if id == "" {
		return "this distribution"
	}
	return id
}

// SupportedReleaseLines describes the supported releases of every family, one line each, for
// the pages and the help. It's built from releaseMinimum, so it always matches what Doctor checks.
func SupportedReleaseLines() []string {
	lines := make([]string, 0, len(Families))
	for _, f := range Families {
		lines = append(lines, FamilyLabel(f)+": "+supportedReleases(f))
	}
	return lines
}
