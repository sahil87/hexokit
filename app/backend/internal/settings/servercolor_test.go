package settings

import "testing"

func firstIndex(int) int { return 0 }

func TestPickDefaultServerColor(t *testing.T) {
	tests := []struct {
		name   string
		colors map[string]string
		want   string
	}{
		{"empty palette starts at the normal shade", map[string]string{}, "1"},
		{"skips used families", map[string]string{"a": "1", "b": "1+3"}, "3"},
		{"family names and legacy values count alike", map[string]string{"a": "red", "b": "orange-dark"}, "3"},
		{"slate and unknown blends do not count", map[string]string{"a": "3+4", "b": "2+6"}, "1"},
		{"normalizes hand-edited values", map[string]string{"a": " 1 + 3 ", "b": "1"}, "3"},
		{
			"every family once: light shade of the first family",
			map[string]string{"a": "1", "b": "1+3", "c": "3", "d": "1+2", "e": "2", "f": "6", "g": "4", "h": "4+5", "i": "1+4", "j": "5"},
			"red-light",
		},
		{
			"within a family the least-used shade wins",
			map[string]string{"a": "red-light", "b": "1+3", "c": "3", "d": "1+2", "e": "2", "f": "6", "g": "4", "h": "4+5", "i": "1+4", "j": "5"},
			"1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pickDefaultServerColor(tt.colors, firstIndex); got != tt.want {
				t.Errorf("pick = %q, want %q", got, tt.want)
			}
		})
	}
}

// Ties between families go through pick, so new workspaces do not all start
// at red.
func TestPickDefaultServerColor_TieBreakUsesPick(t *testing.T) {
	var gotN int
	got := pickDefaultServerColor(map[string]string{"a": "1"}, func(n int) int {
		gotN = n
		return n - 1
	})
	if gotN != len(defaultColorFamilies)-1 {
		t.Errorf("pick called with n = %d, want %d", gotN, len(defaultColorFamilies)-1)
	}
	if got != "5" {
		t.Errorf("pick = %q, want magenta's \"5\"", got)
	}
}

// Every value the picker can hand out passes the server_colors validator.
func TestDefaultServerColorsAreValid(t *testing.T) {
	for _, f := range defaultColorFamilies {
		for _, shade := range defaultColorShades {
			value := storedColorValue(f, shade)
			if _, _, ok := colorCell(value); !ok {
				t.Errorf("%q does not resolve to a family", value)
			}
		}
	}
}

func TestAssignDefaultServerColor(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	red, stale := "1", "1+3"
	if err := SetServerColor("live", &red); err != nil {
		t.Fatal(err)
	}
	if err := SetServerColor("dead", &stale); err != nil {
		t.Fatal(err)
	}

	got, err := assignDefaultServerColor("new", []string{"live", "new"}, firstIndex)
	if err != nil {
		t.Fatal(err)
	}
	// red is taken by a live workspace; orange only by a dead one.
	if got != "1+3" {
		t.Errorf("assigned %q, want orange \"1+3\"", got)
	}
	if stored := GetServerColor("new"); stored == nil || *stored != got {
		t.Errorf("stored = %v, want %q", stored, got)
	}

	again, err := assignDefaultServerColor("live", nil, firstIndex)
	if err != nil {
		t.Fatal(err)
	}
	if again != "1" {
		t.Errorf("existing color replaced: got %q, want \"1\"", again)
	}
}
