// Package analysis compares one arm of an experiment against the control.
//
// The comparison is exact. A rate is an integer count of ten-thousandths, and the
// test statistic is never evaluated as a floating point number: the question "is this
// difference large enough to be worth believing" is settled by cross-multiplying the
// squared statistic against its threshold in whole numbers, which is why two runs over
// the same counts reach the same verdict on every machine.
//
// Squaring is what makes that possible, and squaring is also what throws the
// direction away: (-3)^2 and 3^2 are the same number, so a treatment that lost badly
// is exactly as "large" as one that won by the same margin. The direction therefore
// has to be read separately, from the sign of the difference, and it has to be read
// before anything is called a win.
package analysis

import (
	"math/big"

	"shiyan/internal/model"
	"shiyan/internal/num"
)

// ConfidenceNum and ConfidenceDen are the squared two-sided 95 per cent threshold,
// 1.96^2 = 3.8416, as an exact fraction.
const (
	ConfidenceNum = 38416
	ConfidenceDen = 10000
)

// Arm is one arm's totals for one metric.
type Arm struct {
	VariantID string `json:"variant_id"`
	Name      string `json:"name"`
	Control   bool   `json:"control"`
	Units     int64  `json:"units"`
	Events    int64  `json:"events"`
	// RatePer10k is Events out of Units, in ten-thousandths.
	RatePer10k int64 `json:"rate_per_10k"`
}

// Direction says which way a difference went.
type Direction string

const (
	DirectionUp   Direction = "up"
	DirectionFlat Direction = "flat"
	DirectionDown Direction = "down"
)

// Comparison is one treatment held against the control.
type Comparison struct {
	Treatment Arm `json:"treatment"`
	Control   Arm `json:"control"`
	// AbsLiftPer10k is the difference of the two rates.
	AbsLiftPer10k int64 `json:"abs_lift_per_10k"`
	// RelLiftPer10k is that difference as a share of the control's rate.
	RelLiftPer10k int64 `json:"rel_lift_per_10k"`
	// Direction is which way the treatment moved the metric.
	Direction Direction `json:"direction"`
	// Large reports whether the squared statistic reached the threshold. It says
	// nothing at all about which way the difference went.
	Large bool `json:"large"`
	// Significant reports a difference that is both large enough to believe and
	// pointing the way the metric is supposed to move.
	Significant bool `json:"significant"`
}

// Totals adds up the daily rows of one metric per arm.
func Totals(exp model.Experiment, days []model.Day, metricID string) []Arm {
	byVariant := make(map[string]*Arm, len(exp.Variants))
	out := make([]Arm, 0, len(exp.Variants))
	for _, v := range exp.Variants {
		out = append(out, Arm{VariantID: v.ID, Name: v.Name, Control: v.Control})
	}
	for i := range out {
		byVariant[out[i].VariantID] = &out[i]
	}
	for _, d := range days {
		if d.MetricID != metricID {
			continue
		}
		arm, ok := byVariant[d.VariantID]
		if !ok {
			continue
		}
		arm.Units += d.Units
		arm.Events += d.Events
	}
	for i := range out {
		out[i].RatePer10k = num.Rate(out[i].Events, out[i].Units)
	}
	return out
}

// SignOfDifference is which way the treatment moved the metric, worked out from the
// counts rather than from the rounded rates so that a difference too small to show in
// ten-thousandths still has a direction.
//
// It is the cross product: events_t * units_c against events_c * units_t.
func SignOfDifference(treatment, control Arm) int {
	if treatment.Units <= 0 || control.Units <= 0 {
		return 0
	}
	left := new(big.Int).Mul(big.NewInt(treatment.Events), big.NewInt(control.Units))
	right := new(big.Int).Mul(big.NewInt(control.Events), big.NewInt(treatment.Units))
	return left.Cmp(right)
}

// Large reports whether the squared two-proportion statistic reaches the threshold.
//
// Writing a for the treatment's events, n1 for its units, b and n2 for the control's,
// N for n1+n2 and S for a+b, the squared statistic is
//
//	(a*n2 - b*n1)^2 * N / (n1 * n2 * S * (N - S))
//
// so the comparison against the threshold is a cross-multiplication of whole numbers.
// It is carried out in arbitrary precision because the products overflow a machine
// word well before the counts get interesting, and it is a magnitude only: the square
// has forgotten which arm was ahead.
func Large(treatment, control Arm) bool {
	a, n1 := treatment.Events, treatment.Units
	b, n2 := control.Events, control.Units
	if n1 <= 0 || n2 <= 0 {
		return false
	}
	N := n1 + n2
	S := a + b
	if S <= 0 || N-S <= 0 {
		return false
	}
	diff := new(big.Int).Sub(
		new(big.Int).Mul(big.NewInt(a), big.NewInt(n2)),
		new(big.Int).Mul(big.NewInt(b), big.NewInt(n1)),
	)
	left := new(big.Int).Mul(diff, diff)
	left.Mul(left, big.NewInt(N))
	left.Mul(left, big.NewInt(ConfidenceDen))

	right := new(big.Int).Mul(big.NewInt(n1), big.NewInt(n2))
	right.Mul(right, big.NewInt(S))
	right.Mul(right, big.NewInt(N-S))
	right.Mul(right, big.NewInt(ConfidenceNum))

	return left.Cmp(right) >= 0
}

// pointingTheRightWay reports whether the treatment moved the metric the way it was
// meant to move. The squared statistic is a magnitude only and has no sign, so this is
// the second half of significance: a difference that is large is not yet a win, because
// the same square is shared by a loss of the same size. The direction has to agree with
// the metric's own before the move is called significant.
func pointingTheRightWay(d Direction, want model.Direction) bool {
	switch want {
	case model.DirectionUp:
		return d == DirectionUp
	case model.DirectionDown:
		return d == DirectionDown
	default:
		return false
	}
}

// Compare holds one treatment against the control for one metric.
//
// The statistic is worked out from the difference between the two arms, so a
// comparison that reaches the threshold has been shown to be a real move rather than
// noise, and that is what significance means here. But a real move can be the wrong way:
// the square has thrown the sign away, so the direction is read separately, from the
// counts, and only a move that points the way the metric is supposed to move is
// significant. A large move the other way is still a real move, which is exactly what a
// loss is.
func Compare(treatment, control Arm, want model.Direction) Comparison {
	out := Comparison{
		Treatment:     treatment,
		Control:       control,
		AbsLiftPer10k: num.AbsLift(treatment.RatePer10k, control.RatePer10k),
		RelLiftPer10k: num.RelLift(treatment.RatePer10k, control.RatePer10k),
		Large:         Large(treatment, control),
	}
	switch SignOfDifference(treatment, control) {
	case 1:
		out.Direction = DirectionUp
	case -1:
		out.Direction = DirectionDown
	default:
		out.Direction = DirectionFlat
	}
	out.Significant = out.Large && pointingTheRightWay(out.Direction, want)
	return out
}

// SRM reports whether the traffic actually split the way it was configured to.
//
// The test is the same shape: a squared statistic compared against a threshold in
// whole numbers. For each arm with configured share s out of Scale and observed units
// u out of the total U, the expected count is U*s/Scale, and the statistic is the sum
// of (u - expected)^2 / expected. The threshold is the same 3.8416 as elsewhere, which
// is the one degree of freedom case, so this is only asked of two-arm splits; with
// more arms the worst arm is reported instead.
type SRMReport struct {
	TotalUnits int64    `json:"total_units"`
	Arms       []SRMArm `json:"arms"`
	Mismatch   bool     `json:"mismatch"`
	Worst      SRMArm   `json:"worst"`
	Threshold  [2]int64 `json:"threshold"`
}

// SRMArm is one arm's expected and observed traffic.
type SRMArm struct {
	VariantID     string `json:"variant_id"`
	SplitPer10k   int64  `json:"split_per_10k"`
	ObservedUnits int64  `json:"observed_units"`
	ExpectedUnits int64  `json:"expected_units"`
	// DriftPer10k is how far the observed share is from the configured one.
	DriftPer10k int64 `json:"drift_per_10k"`
}

// CheckSRM works out whether the observed traffic matches the configured split.
func CheckSRM(exp model.Experiment, arms []Arm) SRMReport {
	var total int64
	for _, a := range arms {
		total += a.Units
	}
	out := SRMReport{TotalUnits: total, Threshold: [2]int64{ConfidenceNum, ConfidenceDen}}
	if total <= 0 {
		return out
	}
	stat := new(big.Rat)
	worstDrift := int64(-1)
	for _, a := range arms {
		v, ok := exp.Variant(a.VariantID)
		if !ok {
			continue
		}
		expected := num.Div(total*v.SplitPer10k, num.Scale)
		one := SRMArm{
			VariantID:     a.VariantID,
			SplitPer10k:   v.SplitPer10k,
			ObservedUnits: a.Units,
			ExpectedUnits: expected,
			DriftPer10k:   num.Share(a.Units, total) - v.SplitPer10k,
		}
		out.Arms = append(out.Arms, one)
		if expected > 0 {
			d := a.Units - expected
			stat.Add(stat, new(big.Rat).SetFrac(
				new(big.Int).Mul(big.NewInt(d), big.NewInt(d)),
				big.NewInt(expected),
			))
		}
		drift := one.DriftPer10k
		if drift < 0 {
			drift = -drift
		}
		if drift > worstDrift {
			worstDrift = drift
			out.Worst = one
		}
	}
	threshold := new(big.Rat).SetFrac64(ConfidenceNum, ConfidenceDen)
	out.Mismatch = stat.Cmp(threshold) >= 0
	return out
}
