package activity

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestParseFilterMeta(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/v1/activities?meta.targets=synapse&meta.run_id=r1&meta.targets=clockwork&q=x", nil)
	f, err := ParseFilter(r)
	if err != nil {
		t.Fatal(err)
	}
	want := []MetaMatch{{"run_id", "r1"}, {"targets", "clockwork"}, {"targets", "synapse"}}
	if !reflect.DeepEqual(f.Meta, want) {
		t.Fatalf("Meta = %v, want %v (sorted)", f.Meta, want)
	}

	var args []any
	where := f.Where("ws", &args)
	// Every match is its own condition, so they all have to hold.
	if n := strings.Count(where, "e.metadata -> "); n != 3 {
		t.Fatalf("want 3 metadata conditions, got %d in %s", n, where)
	}
	for _, a := range []any{"run_id", "r1", "targets", "clockwork", "synapse"} {
		found := false
		for _, b := range args {
			if b == a {
				found = true
			}
		}
		if !found {
			t.Errorf("argument %q missing from %v", a, args)
		}
	}
	// Keys and values are bound, never spliced into the SQL.
	if strings.Contains(where, "clockwork") || strings.Contains(where, "targets") {
		t.Errorf("value leaked into SQL: %s", where)
	}
}

func TestParseFilterMetaRejects(t *testing.T) {
	for _, qs := range []string{
		"meta.=x",                            // no key
		"meta.bad-key=x",                     // key outside [A-Za-z0-9_]
		"meta.k=",                            // empty value
		"meta.k=" + strings.Repeat("v", 201), // value too long
		"meta.a=1&meta.b=1&meta.c=1&meta.d=1&meta.e=1&meta.f=1", // too many
	} {
		r := httptest.NewRequest("GET", "/api/v1/activities?"+qs, nil)
		if _, err := ParseFilter(r); err == nil {
			t.Errorf("%s: want an error", qs)
		}
	}
}

func TestParseFilterIgnoresOtherParams(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/v1/activities?metadata=x&limit=5", nil)
	f, err := ParseFilter(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Meta) != 0 {
		t.Fatalf("Meta = %v, want none", f.Meta)
	}
}
