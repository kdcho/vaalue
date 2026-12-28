package hotkey

import "testing"

func TestParseCombo(t *testing.T) {
	c, err := ParseCombo("Ctrl+D")
	if err != nil {
		t.Fatalf("ParseCombo(Ctrl+D): %v", err)
	}
	if c.Mods != ModCtrl || c.VK != 'D' {
		t.Fatalf("got mods=%d vk=%d, want Ctrl+D", c.Mods, c.VK)
	}

	c2, err := ParseCombo("Ctrl+Shift+F5")
	if err != nil {
		t.Fatalf("ParseCombo(Ctrl+Shift+F5): %v", err)
	}
	if c2.Mods != (ModCtrl|ModShift) || c2.VK != 0x74 {
		t.Fatalf("got mods=%d vk=0x%x, want Ctrl+Shift+F5(0x74)", c2.Mods, c2.VK)
	}

	c3, err := ParseCombo("F5")
	if err != nil {
		t.Fatalf("ParseCombo(F5): %v", err)
	}
	if c3.Mods != 0 || c3.VK != 0x74 {
		t.Fatalf("got mods=%d vk=0x%x, want F5(0x74)", c3.Mods, c3.VK)
	}

	if _, err := ParseCombo("Ctrl+"); err == nil {
		t.Errorf("expected error for missing primary key")
	}
	if _, err := ParseCombo("Ctrl+A+B"); err == nil {
		t.Errorf("expected error for duplicate primary keys")
	}
}
