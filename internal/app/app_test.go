package app

import "testing"

func TestVersion(t *testing.T) {
	a := Nueva(nil, "", nil, nil)
	if v := a.Version(); v != "dev" {
		t.Fatalf("sin fijar versión debía ser 'dev', fue %q", v)
	}
	FijarVersion(a, "1.0.1")
	if v := a.Version(); v != "1.0.1" {
		t.Fatalf("version = %q, quería 1.0.1", v)
	}
}
