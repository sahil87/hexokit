package settings

import (
	"math/rand"

	"hexokit/internal/validate"
)

// defaultColorFamily is one picker hue family with the legacy descriptor its
// normal shade is stored as. Mirrors themes.ts HUE_FAMILIES minus slate: the
// gray family reads as "uncolored", so it is never handed out by default.
type defaultColorFamily struct {
	name   string
	legacy string
}

var defaultColorFamilies = []defaultColorFamily{
	{"red", "1"},
	{"orange", "1+3"},
	{"amber", "3"},
	{"olive", "1+2"},
	{"green", "2"},
	{"teal", "6"},
	{"blue", "4"},
	{"violet", "4+5"},
	{"purple", "1+4"},
	{"magenta", "5"},
}

// defaultColorShades is the shade preference order: the normal row first, then
// the light and dark rows once every family is taken at that shade.
var defaultColorShades = []string{"", "-light", "-dark"}

// storedColorValue is the value the picker's write seam would store for a
// family/shade: the legacy descriptor for the normal shade (familyToLegacy),
// the suffixed family name otherwise.
func storedColorValue(f defaultColorFamily, shade string) string {
	if shade == "" {
		return f.legacy
	}
	return f.name + shade
}

// colorCell resolves a stored color value to its family index and shade
// suffix; ok is false for slate and for blends outside the family map.
func colorCell(value string) (family int, shade string, ok bool) {
	normalized, valid := validate.NormalizeColorValue(value)
	if !valid {
		return 0, "", false
	}
	for i, f := range defaultColorFamilies {
		if normalized == f.legacy || normalized == f.name {
			return i, "", true
		}
		for _, s := range defaultColorShades[1:] {
			if normalized == f.name+s {
				return i, s, true
			}
		}
	}
	return 0, "", false
}

// pickDefaultServerColor returns the least-used color among the workspaces in
// colors: the family with the fewest uses wins, then the shade cell with the
// fewest uses within it, then the earlier shade. Ties between families are
// broken by pick(n), which returns an index in [0, n).
func pickDefaultServerColor(colors map[string]string, pick func(n int) int) string {
	familyUses := make([]int, len(defaultColorFamilies))
	cellUses := make(map[string]int)
	for _, value := range colors {
		if family, shade, ok := colorCell(value); ok {
			familyUses[family]++
			cellUses[storedColorValue(defaultColorFamilies[family], shade)]++
		}
	}

	least := familyUses[0]
	for _, n := range familyUses[1:] {
		least = min(least, n)
	}
	var candidates []int
	for i, n := range familyUses {
		if n == least {
			candidates = append(candidates, i)
		}
	}
	family := defaultColorFamilies[candidates[pick(len(candidates))]]

	best := storedColorValue(family, defaultColorShades[0])
	for _, shade := range defaultColorShades[1:] {
		if value := storedColorValue(family, shade); cellUses[value] < cellUses[best] {
			best = value
		}
	}
	return best
}

// AssignDefaultServerColor gives a newly created workspace a color when it has
// none. A name that already carries a color keeps it, so recreating a
// workspace brings its old color back. Only the colors of live workspaces
// count toward "used": stale entries for killed workspaces stay in the file
// but do not crowd the palette. Returns the workspace's color after the call.
func AssignDefaultServerColor(server string, live []string) (string, error) {
	return assignDefaultServerColor(server, live, rand.Intn)
}

func assignDefaultServerColor(server string, live []string, pick func(n int) int) (string, error) {
	var assigned string
	err := Update(func(s *Settings) (bool, error) {
		if existing, ok := s.ServerColors[server]; ok && existing != "" {
			assigned = existing
			return false, nil
		}
		used := make(map[string]string, len(live))
		for _, name := range live {
			if name == server {
				continue
			}
			if value, ok := s.ServerColors[name]; ok {
				used[name] = value
			}
		}
		assigned = pickDefaultServerColor(used, pick)
		if s.ServerColors == nil {
			s.ServerColors = make(map[string]string)
		}
		s.ServerColors[server] = assigned
		return true, nil
	})
	if err != nil {
		return "", err
	}
	return assigned, nil
}
