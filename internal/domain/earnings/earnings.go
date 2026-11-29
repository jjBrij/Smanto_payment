package earnings

import "errors"

var ErrNegative = errors.New("earnings: negative result")

func ComputeSellerPayable(gross, commission, tax, penalty, incentive int64) (int64, error) {
	v := gross - commission - tax - penalty + incentive
	if v < 0 {
		return 0, ErrNegative
	}
	return v, nil
}

func ComputeRiderPayable(fee, incentive, tip, penalty, advance int64) (int64, error) {
	v := fee + incentive + tip - penalty - advance
	if v < 0 {
		return 0, ErrNegative
	}
	return v, nil
}
