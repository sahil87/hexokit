package settings

import (
	"encoding/json"
	"testing"
)

func TestWhatsNewSetting(t *testing.T) {
	const key = "announcements.whats_new"
	s := parse("")
	if !s.WhatsNew {
		t.Fatal("missing setting must default on")
	}
	if err := ApplyValue(&s, key, json.RawMessage("false")); err != nil {
		t.Fatal(err)
	}
	if parse(serialize(s)).WhatsNew {
		t.Fatal("off did not survive a round trip")
	}
	if err := ApplyValue(&s, key, json.RawMessage("null")); err != nil {
		t.Fatal(err)
	}
	if !parse(serialize(s)).WhatsNew {
		t.Fatal("reset did not restore the default")
	}
	for _, info := range Registry() {
		if info.Key == key && info.Live && info.UI && info.Description == "Show what's-new banners (loaded from GitHub Pages)" {
			return
		}
	}
	t.Fatal("missing settings registry metadata")
}
