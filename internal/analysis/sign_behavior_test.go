package analysis

import (
	"testing"

	"shiyan/internal/model"
)

// The test statistic is compared as a square, which is what lets the whole comparison
// be done in exact whole numbers. A square has no sign: a treatment that lost by fifty
// ten-thousandths and one that won by fifty are the same magnitude. So "the difference
// is large enough to believe" and "the treatment won" are two different questions, and
// the second one needs the direction, which has to come from the counts.

// armOf builds one arm from its counts.
func armOf(id string, control bool, events, units int64) Arm {
	a := Arm{VariantID: id, Name: id, Control: control, Units: units, Events: events}
	a.RatePer10k = rateOf(events, units)
	return a
}

func rateOf(events, units int64) int64 {
	if units <= 0 {
		return 0
	}
	return (2*events*10000 + units) / (2 * units)
}

func TestSignALargeDropIsNotAWin(t *testing.T) {
	// The shipped dataset's own case: the treatment converted 3990 of 42000 against
	// the control's 4200 of 42000. That is a loss of fifty ten-thousandths on a base
	// of a thousand, and there is enough traffic behind it to believe it.
	treat := armOf("treat", false, 3990, 42000)
	control := armOf("control", true, 4200, 42000)

	if !Large(treat, control) {
		t.Fatalf("this much traffic behind a fifty point drop is a large difference")
	}
	if got := SignOfDifference(treat, control); got != -1 {
		t.Fatalf("SignOfDifference = %d, want -1 (the treatment converted less)", got)
	}

	got := Compare(treat, control, model.DirectionUp)
	if !got.Large {
		t.Fatalf("Large = false")
	}
	if got.Direction != DirectionDown {
		t.Fatalf("Direction = %q, want %q", got.Direction, DirectionDown)
	}
	if got.Significant {
		t.Fatalf("a large difference in the wrong direction is not a significant win: %+v", got)
	}
	if got.AbsLiftPer10k != -50 {
		t.Fatalf("AbsLiftPer10k = %d, want -50", got.AbsLiftPer10k)
	}
}

func TestSignAWinAndALossOfTheSameSizeAreTheSameMagnitude(t *testing.T) {
	control := armOf("control", true, 4200, 42000)
	worse := armOf("worse", false, 3990, 42000)
	better := armOf("better", false, 4410, 42000)

	// Symmetric counts, so the magnitude cannot tell them apart.
	if Large(worse, control) != Large(better, control) {
		t.Fatalf("a symmetric win and loss must be equally large: %v vs %v",
			Large(worse, control), Large(better, control))
	}
	down := Compare(worse, control, model.DirectionUp)
	up := Compare(better, control, model.DirectionUp)
	if down.Large != up.Large {
		t.Fatalf("Large differs: %v vs %v", down.Large, up.Large)
	}
	if down.Significant {
		t.Fatalf("the loss must not be significant: %+v", down)
	}
	if !up.Significant {
		t.Fatalf("the win must be significant: %+v", up)
	}
	if down.Direction == up.Direction {
		t.Fatalf("both directions came back as %q", down.Direction)
	}
}

func TestSignFollowsTheMetricsOwnDirection(t *testing.T) {
	// A metric that is supposed to go down, such as a crash rate: the treatment that
	// lowered it is the winner, and the one that raised it is not.
	control := armOf("control", true, 4200, 42000)
	lower := armOf("lower", false, 3990, 42000)
	higher := armOf("higher", false, 4410, 42000)

	if got := Compare(lower, control, model.DirectionDown); !got.Significant {
		t.Fatalf("lowering a metric that should go down is a win: %+v", got)
	}
	if got := Compare(higher, control, model.DirectionDown); got.Significant {
		t.Fatalf("raising a metric that should go down is not a win: %+v", got)
	}
}

func TestSignOfDifferenceReadsTheCountsNotTheRoundedRates(t *testing.T) {
	// Two arms whose rounded rates are equal but whose counts are not: the direction
	// still has to come out.
	treat := armOf("treat", false, 30001, 100000)
	control := armOf("control", true, 30000, 100000)
	if treat.RatePer10k != control.RatePer10k {
		t.Fatalf("this case needs two equal rounded rates, got %d and %d",
			treat.RatePer10k, control.RatePer10k)
	}
	if got := SignOfDifference(treat, control); got != 1 {
		t.Fatalf("SignOfDifference = %d, want 1", got)
	}
	if got := Compare(treat, control, model.DirectionUp); got.Direction != DirectionUp {
		t.Fatalf("Direction = %q, want %q", got.Direction, DirectionUp)
	}
}

func TestSignOfAnEqualPairIsFlat(t *testing.T) {
	a := armOf("a", false, 4200, 42000)
	b := armOf("b", true, 4200, 42000)
	if got := SignOfDifference(a, b); got != 0 {
		t.Fatalf("SignOfDifference = %d, want 0", got)
	}
	got := Compare(a, b, model.DirectionUp)
	if got.Direction != DirectionFlat {
		t.Fatalf("Direction = %q, want %q", got.Direction, DirectionFlat)
	}
	if got.Significant {
		t.Fatalf("an identical pair is not significant: %+v", got)
	}
}

// A difference too small to believe is not significant whichever way it points, so this
// one passes either way: it is the control.
func TestSignASmallDifferenceIsNeverSignificant(t *testing.T) {
	control := armOf("control", true, 3361, 28000)
	treat := armOf("treat", false, 3416, 28000)
	got := Compare(treat, control, model.DirectionUp)
	if got.Large {
		t.Fatalf("this difference is too small to believe: %+v", got)
	}
	if got.Significant {
		t.Fatalf("Significant = true on a difference that is not large: %+v", got)
	}
	if got.Direction != DirectionUp {
		t.Fatalf("Direction = %q, want %q", got.Direction, DirectionUp)
	}
}

// An arm with no traffic has no comparison to make. Also a control.
func TestSignWithNoTrafficIsNotLarge(t *testing.T) {
	control := armOf("control", true, 0, 0)
	treat := armOf("treat", false, 100, 1000)
	if Large(treat, control) {
		t.Fatalf("an empty control cannot make a large difference")
	}
	if got := SignOfDifference(treat, control); got != 0 {
		t.Fatalf("SignOfDifference = %d, want 0", got)
	}
}
