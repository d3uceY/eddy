package modes

import (
	"reflect"
	"testing"
)

func TestReportedAlwaysAddsDryRun(t *testing.T) {
	for _, m := range All {
		got := Reported(m)
		if got[0] != DryRun {
			t.Fatalf("Reported(%s) = %v", m, got)
		}
		if m == DryRun && len(got) != 1 {
			t.Fatalf("dry-run duplicated: %v", got)
		}
	}
	if !reflect.DeepEqual(Reported(Guide), []Mode{DryRun, Guide}) {
		t.Fatal("guide order")
	}
}

func TestEffective(t *testing.T) {
	cases := []struct {
		in       Mode
		provider string
		consent  bool
		want     Mode
	}{
		{Drive, "openai:gpt", false, Background},
		{Drive, "openai:gpt", true, Drive},
		{DryRun, "fake:demo", true, DryRun},
		{Background, "fake:demo", true, DryRun},
		{Guide, "fake:demo", true, Guide},
		{Mode("bogus"), "openai:gpt", false, DryRun},
		{Background, "openrouter:x/y", true, Background},
	}
	for _, c := range cases {
		if got := Effective(c.in, c.provider, c.consent); got != c.want {
			t.Errorf("Effective(%s,%s,%v)=%s want %s", c.in, c.provider, c.consent, got, c.want)
		}
	}
}

func TestCheckMirrorsRustClient(t *testing.T) {
	drive, guide := Drive, Guide
	if err := Check(DryRun, &drive, true, true); err == nil || err.Error() != "bad_command: mode drive in a dry-run session" {
		t.Fatalf("cmd mode error: %v", err)
	}
	if err := Check(Guide, nil, true, true); err == nil || err.Error() != "bad_command: guide mode never acts" {
		t.Fatalf("guide: %v", err)
	}
	if err := Check(Background, nil, false, false); err == nil || err.Error() != "no_target_app" {
		t.Fatalf("background: %v", err)
	}
	if err := Check(Background, nil, false, true); err != nil {
		t.Fatalf("bound background: %v", err)
	}
	if err := Check(Drive, nil, false, true); err == nil || err.Error() != "bad_command: drive needs consent" {
		t.Fatalf("drive: %v", err)
	}
	if err := Check(Drive, nil, true, false); err != nil {
		t.Fatalf("drive with consent: %v", err)
	}
	if err := Check(DryRun, nil, false, false); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if err := Check(Guide, &guide, true, true); err == nil {
		t.Fatal("guide with matching cmd mode still refuses action")
	}
}

func TestValidateAvailable(t *testing.T) {
	if err := ValidateAvailable("bogus", All, true); err == nil {
		t.Fatal("wanted unavailable")
	}
	if err := ValidateAvailable(Drive, Reported(Drive), false); err == nil || err.Error() != "drive requires explicit app consent" {
		t.Fatal(err)
	}
	if err := ValidateAvailable(Guide, Reported(Guide), false); err != nil {
		t.Fatal(err)
	}
}

func TestGuideAllowListMatchesReference(t *testing.T) {
	for _, v := range []string{"say", "done", "note", "task", "wait", "inspect", "point_at", "el_point", "box", "arrow", "answer", "clear", "el_box"} {
		if !GuideAllows(v) {
			t.Errorf("guide should allow %q", v)
		}
	}
	for _, v := range []string{"click", "type", "press", "open", "drag", "scroll", "move", "hold", "copy", "focus", "el_press"} {
		if GuideAllows(v) {
			t.Errorf("guide must refuse %q", v)
		}
	}
	if !GuideAllows("rectangle") {
		t.Fatal("alias should map to box")
	}
	if GuideAllowsRaw("ink click 1 2") {
		t.Fatal("ink must not smuggle an acting verb")
	}
	if !GuideAllowsRaw("ink   arrow 1 2 3 4") {
		t.Fatal("ink draw should pass")
	}
}
