package policy

import (
	"testing"

	d "github.com/stanleygomes/sinai/internal/domain"
)

func TestWholeTable(t *testing.T) {
	classes := []d.Class{d.ClassRead, d.ClassInsert, d.ClassChange, d.ClassSchema, d.ClassDestructive, d.ClassUnknown, d.ClassForbidden}
	want := map[d.Level]map[bool]string{ // by production; one letter per class
		d.Read:     {true: "RDDDDDD", false: "RDDDDDD"},
		d.Approval: {true: "RAAAAAD", false: "RAAAAAD"},
		d.Write:    {true: "RAAAAAD", false: "RRRAAAD"},
	}
	letter := map[Decision]byte{Run: 'R', Ask: 'A', Deny: 'D'}
	for _, l := range d.Levels() {
		for _, e := range d.Environments() {
			for i, c := range classes {
				got := letter[Decide(l, e, c)]
				if got != want[l][e == d.Production][i] {
					t.Errorf("%s %s %s: got %c", l, e, c, got)
				}
			}
		}
	}
}

func TestUnknownIsDenied(t *testing.T) {
	for _, got := range []Decision{
		Decide("", d.Test, d.ClassRead), Decide("admin", d.Test, d.ClassRead),
		Decide(d.Write, "", d.ClassRead), Decide(d.Write, d.Test, -1), Decide(d.Write, d.Test, 99),
	} {
		if got != Deny {
			t.Errorf("got %s", got)
		}
	}
	if CheckGrant(d.Write, d.Production) == nil || CheckGrant("x", d.Test) == nil {
		t.Error("bad grant accepted")
	}
}
