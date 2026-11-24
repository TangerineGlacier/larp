package task

import "testing"

func TestLoadConfig(t *testing.T) {
	c, err := LoadConfig("# comment\nname = demo\n\nport=9000\n")
	if err != nil || c["name"] != "demo" || c["port"] != "9000" {
		t.Fatalf("LoadConfig = %v, %v", c, err)
	}
	if _, err := LoadConfig("oops"); err == nil {
		t.Error("a line without = was accepted")
	}
	if p, err := Port("x=1"); err != nil || p != "8080" {
		t.Errorf("Port = %q, %v", p, err)
	}
}
