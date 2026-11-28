package tour

import "testing"

func TestMemory_AdvancesOnlyFromTheStepItIsAt(t *testing.T) {
	m := NewMemory()
	if p, _ := m.Get(); p.Step != "welcome" || p.Dismissed {
		t.Fatalf("start = %+v", p)
	}
	if ok, _ := m.Advance("namespaces", "dashboards"); ok {
		t.Error("advanced from a step it was not at")
	}
	if ok, _ := m.Advance("welcome", "namespaces"); !ok {
		t.Error("did not advance from its step")
	}
	m.Dismiss()
	if p, _ := m.Get(); p.Step != "namespaces" || !p.Dismissed {
		t.Errorf("after = %+v", p)
	}
}
