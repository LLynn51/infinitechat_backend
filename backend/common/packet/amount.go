package packet

import (
	"backend/common/account"
	"crypto/rand"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

const MaxCount = 200
const MaxShare int64 = 20000

var amountPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,7})(\.[0-9]{1,2})?$`)

func ParseAmount(value string) (int64, error) {
	if !amountPattern.MatchString(value) {
		return 0, account.Invalid
	}
	parts := strings.Split(value, ".")
	yuan, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, account.Invalid
	}
	var cents int64
	if len(parts) == 2 {
		fraction := parts[1]
		if len(fraction) == 1 {
			fraction += "0"
		}
		cents, _ = strconv.ParseInt(fraction, 10, 64)
	}
	amount := yuan*100 + cents
	if amount <= 0 || amount > MaxShare*MaxCount {
		return 0, account.Invalid
	}
	return amount, nil
}

// Allocate executes exactly count iterations, including the one-cent remainder
// case. Every share is bounded, and the sum is exact for both allocation modes.
func Allocate(total int64, count, kind int) ([]int64, error) {
	if count < 1 || count > MaxCount || kind < 0 || kind > 1 || total < int64(count) || total > MaxShare*int64(count) {
		return nil, account.Invalid
	}
	shares := make([]int64, count)
	if kind == 0 {
		for i := range shares {
			shares[i] = total / int64(count)
			if int64(i) < total%int64(count) {
				shares[i]++
			}
		}
		return shares, nil
	}
	remaining := total
	for i := range shares {
		left := int64(count - i)
		low := max(int64(1), remaining-(left-1)*MaxShare)
		high := min(MaxShare, remaining-(left-1))
		// Limit early draws to twice the remaining mean, while reserving enough
		// capacity for later shares when the total is close to the per-share cap.
		high = max(low, min(high, 2*remaining/left))
		n, err := rand.Int(rand.Reader, big.NewInt(high-low+1))
		if err != nil {
			return nil, err
		}
		shares[i] = low + n.Int64()
		remaining -= shares[i]
	}
	return shares, nil
}
