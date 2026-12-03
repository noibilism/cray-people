package payengine

import (
	"fmt"
	"strconv"
	"strings"
)

// NextPeriod returns the "YYYY-MM" key n months after period.
func NextPeriod(period string, n int) (string, error) {
	parts := strings.Split(period, "-")
	if len(parts) != 2 || len(parts[0]) != 4 || len(parts[1]) != 2 {
		return "", invalid("period %q must be YYYY-MM", period)
	}
	y, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || m < 1 || m > 12 {
		return "", invalid("period %q must be YYYY-MM", period)
	}
	idx := y*12 + (m - 1) + n
	if idx < 0 {
		return "", invalid("period out of range")
	}
	return fmt.Sprintf("%04d-%02d", idx/12, idx%12+1), nil
}

// BuildLoanSchedule builds an equal-installment schedule starting at
// startPeriod ("YYYY-MM") over n months. Interest is flat:
// principal * annualInterestBp/10000 * n/12, rounded half-up, added to the
// principal and split with the largest-remainder method so the installments
// sum exactly to principal plus interest (earlier installments absorb the
// remainder minor units). annualInterestBp 0 gives an interest-free loan.
func BuildLoanSchedule(principal Money, n int, startPeriod string, annualInterestBp int64) ([]Installment, error) {
	if n <= 0 || n > 600 {
		return nil, invalid("installments must be between 1 and 600")
	}
	if principal.Minor <= 0 {
		return nil, invalid("principal must be positive")
	}
	if annualInterestBp < 0 || annualInterestBp > 100000 {
		return nil, invalid("interest out of range")
	}
	interest, err := principal.MulDiv(annualInterestBp*int64(n), 10000*12, HalfUp)
	if err != nil {
		return nil, err
	}
	total, err := principal.Add(interest)
	if err != nil {
		return nil, err
	}
	w := make([]int64, n)
	for i := range w {
		w[i] = 1
	}
	parts, err := total.Allocate(w)
	if err != nil {
		return nil, err
	}
	out := make([]Installment, n)
	for i := 0; i < n; i++ {
		p, err := NextPeriod(startPeriod, i)
		if err != nil {
			return nil, err
		}
		out[i] = Installment{Period: p, Amount: parts[i]}
	}
	return out, nil
}

// LoanBalance returns the unpaid amount of a schedule on or after fromPeriod.
func LoanBalance(schedule []Installment, currency, fromPeriod string) (Money, error) {
	acc := Zero(currency)
	var err error
	for _, s := range schedule {
		if s.Period >= fromPeriod {
			if acc, err = acc.Add(s.Amount); err != nil {
				return Money{}, err
			}
		}
	}
	return acc, nil
}
