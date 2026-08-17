// Package num is the arithmetic every board in this service is printed from.
//
// Nothing here uses floating point. A rate is carried as an integer count of
// ten-thousandths (one basis point is 100 of them), a lift is the difference of two
// such integers, and a relative lift is again ten-thousandths. Every division rounds
// half away from zero, and every division states what it does when the denominator is
// zero, because a segment with no traffic in it is an ordinary thing to be asked
// about rather than an accident. The consequence is that two runs over the same
// numbers print the same digits on every machine and on every architecture.
package num

import "shiyan/internal/errs"

// Scale is how many parts a whole is cut into: a rate of 1234 means 1234 parts in
// ten thousand, that is 12.34 per cent.
const Scale = 10000

// Div divides and rounds half away from zero.
//
// It is the only rounding in the service. Truncation would bias every rate towards
// zero, and a bias that small is exactly the kind that survives review and then
// decides an experiment.
func Div(top, bottom int64) int64 {
	if bottom == 0 {
		return 0
	}
	neg := (top < 0) != (bottom < 0)
	t, b := top, bottom
	if t < 0 {
		t = -t
	}
	if b < 0 {
		b = -b
	}
	q := (2*t + b) / (2 * b)
	if neg {
		return -q
	}
	return q
}

// Rate is how many of the units converted, in ten-thousandths.
//
// No units means no rate to speak of, which is 0 rather than a failure: the caller
// asking for a segment nobody landed in gets an empty answer, not an error.
func Rate(events, units int64) int64 {
	if units <= 0 {
		return 0
	}
	return Div(events*Scale, units)
}

// AbsLift is how much better the treatment did, in ten-thousandths.
func AbsLift(treatRate, controlRate int64) int64 {
	return treatRate - controlRate
}

// RelLift is how much better the treatment did as a share of the control, in
// ten-thousandths. A control that converted nobody has no share to speak of.
func RelLift(treatRate, controlRate int64) int64 {
	if controlRate == 0 {
		return 0
	}
	return Div((treatRate-controlRate)*Scale, controlRate)
}

// Text writes a ten-thousandths value the way every board prints it: a signed
// decimal with two places, so 1234 reads as 12.34 and -5 reads as -0.05.
func Text(value int64) string {
	sign := ""
	if value < 0 {
		sign = "-"
		value = -value
	}
	whole := value / 100
	frac := value % 100
	return sign + itoa(whole) + "." + pad2(frac)
}

// Percent writes a ten-thousandths value as a percentage string with two places.
func Percent(value int64) string {
	return Text(value) + "%"
}

// Sum adds a run of numbers.
func Sum(values []int64) int64 {
	var total int64
	for _, v := range values {
		total += v
	}
	return total
}

// Mean is the average of a run of numbers, rounded half away from zero. An empty run
// has no average, which is 0.
func Mean(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	return Div(Sum(values), int64(len(values)))
}

// RollingMean is the trailing average of a run of numbers over a window.
//
// Entry i is the average of the window that ends at i, that is of the values at
// i-window+1 through i inclusive. Early entries have less than a full window behind
// them, so they average what there is: entry 0 is the first value itself. The window
// therefore never reaches back past the start of the run, and the result is always
// exactly as long as the run.
func RollingMean(values []int64, window int) ([]int64, error) {
	if window <= 0 {
		return nil, errs.New(errs.CodeBadRequest, "window %d must be positive", window)
	}
	out := make([]int64, 0, len(values))
	for i := range values {
		from := i - window + 1
		if from < 0 {
			from = 0
		}
		out = append(out, Mean(values[from:i+1]))
	}
	return out, nil
}

// Share is what part of a whole a value is, in ten-thousandths.
func Share(part, whole int64) int64 {
	if whole <= 0 {
		return 0
	}
	return Div(part*Scale, whole)
}

// itoa writes a non-negative number without going through fmt.
func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b [24]byte
	at := len(b)
	for n > 0 {
		at--
		b[at] = byte('0' + n%10)
		n /= 10
	}
	return string(b[at:])
}

// pad2 writes a number below one hundred with two digits.
func pad2(n int64) string {
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}
