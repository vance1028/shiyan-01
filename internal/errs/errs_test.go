package errs

import (
	"errors"
	"fmt"
	"testing"
)

func TestCodesAreTheFiveTheServiceKnows(t *testing.T) {
	want := []Code{CodeNotFound, CodeBadRequest, CodeConflict, CodeUnprocessable, CodeInternal}
	got := Codes()
	if len(got) != len(want) {
		t.Fatalf("codes = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("code %d = %s, want %s", i, got[i], want[i])
		}
		if !Known(want[i]) {
			t.Fatalf("%s is not known", want[i])
		}
	}
	if Known(Code("NOPE")) {
		t.Fatalf("NOPE must not be known")
	}
	got[0] = Code("NOPE")
	if Codes()[0] != CodeNotFound {
		t.Fatalf("changing what was handed back reached the table")
	}
}

func TestSentinelIsOneValuePerKind(t *testing.T) {
	for _, c := range Codes() {
		if Sentinel(c) != Sentinel(c) {
			t.Fatalf("%s: two lookups gave two values", c)
		}
	}
	if Sentinel(Code("NOPE")) != ErrInternal {
		t.Fatalf("an unknown code must fall back to the internal one")
	}
}

func TestFaultPrintsAndClassifies(t *testing.T) {
	plain := New(CodeNotFound, "no experiment %q", "exp-x")
	if got, want := plain.Error(), `NOT_FOUND: no experiment "exp-x"`; got != want {
		t.Fatalf("printed %q, want %q", got, want)
	}
	if got := CodeOf(plain); got != CodeNotFound {
		t.Fatalf("code = %s", got)
	}
	if !NotFound(plain) {
		t.Fatalf("NotFound = false")
	}
	if !errors.Is(plain, ErrNotFound) {
		t.Fatalf("a not-found fault must count as the not-found kind")
	}
}

func TestWrapKeepsTheKindReachableThroughAnOuterLayer(t *testing.T) {
	inner := New(CodeUnprocessable, "metric has no traffic")
	outer := Wrap(CodeInternal, inner, "cannot build the table")
	if got := CodeOf(outer); got != CodeInternal {
		t.Fatalf("code = %s, want %s", got, CodeInternal)
	}
	if !errors.Is(outer, ErrUnprocessable) {
		t.Fatalf("the inner kind must still be reachable")
	}
	if got := errors.Unwrap(outer); got != inner {
		t.Fatalf("unwrap gave %v", got)
	}
	if Wrap(CodeInternal, nil, "nothing underneath").Error() != "INTERNAL: nothing underneath" {
		t.Fatalf("wrapping nothing must read as a plain fault")
	}
}

func TestUnknownCodeFallsBackToInternal(t *testing.T) {
	if got := CodeOf(New(Code("NOPE"), "x")); got != CodeInternal {
		t.Fatalf("code = %s", got)
	}
	if got := CodeOf(errors.New("bare")); got != CodeInternal {
		t.Fatalf("a bare failure classifies as %s", got)
	}
	if got := CodeOf(nil); got != Code("") {
		t.Fatalf("no failure classifies as %q", got)
	}
}

func TestTwoFaultsOfOneKindCountAsEachOther(t *testing.T) {
	a := New(CodeConflict, "one")
	b := New(CodeConflict, "another")
	if !errors.Is(a, b) {
		t.Fatalf("two conflicts must count as the same kind")
	}
	if errors.Is(a, New(CodeNotFound, "x")) {
		t.Fatalf("a conflict must not count as a not-found")
	}
}

func TestNilFaultSaysNothing(t *testing.T) {
	var f *Fault
	if f.Error() != "" {
		t.Fatalf("a nil fault printed %q", f.Error())
	}
	if f.Unwrap() != nil {
		t.Fatalf("a nil fault unwrapped to something")
	}
	if f.Is(ErrNotFound) {
		t.Fatalf("a nil fault counted as a kind")
	}
}

func TestKindSurvivesAThirdPartyWrap(t *testing.T) {
	err := fmt.Errorf("while reading: %w", New(CodeBadRequest, "day is not a number"))
	if got := CodeOf(err); got != CodeBadRequest {
		t.Fatalf("code = %s, want %s", got, CodeBadRequest)
	}
}
