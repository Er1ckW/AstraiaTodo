package protocol

import (
	"errors"
	"fmt"
	"strings"
)

// Base62Digits defines the lexicographically ordered base-62 alphabet (ASCII 0-9 < A-Z < a-z).
const Base62Digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

var (
	ErrInvalidOrderKey   = errors.New("invalid fractional index key")
	ErrInvalidKeyOrder   = errors.New("prev key must be strictly less than next key")
	ErrNegativeKeyCount  = errors.New("key count must be non-negative")
	smallIntegerZero = "a0"
)

// InitialKey returns the canonical first fractional index key ("a0").
func InitialKey() string {
	return smallIntegerZero
}

func digitIndex(b byte) (int, bool) {
	switch {
	case b >= '0' && b <= '9':
		return int(b - '0'), true
	case b >= 'A' && b <= 'Z':
		return int(b-'A') + 10, true
	case b >= 'a' && b <= 'z':
		return int(b-'a') + 36, true
	default:
		return -1, false
	}
}

func getIntegerLength(head byte) (int, error) {
	if head >= 'a' && head <= 'z' {
		return int(head-'a') + 2, nil
	}
	if head >= 'A' && head <= 'Z' {
		return int('Z'-head) + 2, nil
	}
	return 0, fmt.Errorf("%w: invalid order key head %q", ErrInvalidOrderKey, head)
}

func validateOrderKey(key string) error {
	if key == "" {
		return fmt.Errorf("%w: empty key", ErrInvalidOrderKey)
	}
	// Smallest possible integer sentinel "A000...0" is invalid.
	if key == "A"+strings.Repeat("0", 26) {
		return fmt.Errorf("%w: reserved minimum key", ErrInvalidOrderKey)
	}
	iLen, err := getIntegerLength(key[0])
	if err != nil {
		return err
	}
	if iLen > len(key) {
		return fmt.Errorf("%w: truncated integer part in %q", ErrInvalidOrderKey, key)
	}
	for i := 1; i < len(key); i++ {
		if _, ok := digitIndex(key[i]); !ok {
			return fmt.Errorf("%w: invalid digit %q in %q", ErrInvalidOrderKey, key[i], key)
		}
	}
	if len(key) > iLen && key[len(key)-1] == Base62Digits[0] {
		return fmt.Errorf("%w: trailing zero in fractional part of %q", ErrInvalidOrderKey, key)
	}
	return nil
}

func getIntegerPart(key string) (string, error) {
	iLen, err := getIntegerLength(key[0])
	if err != nil {
		return "", err
	}
	if iLen > len(key) {
		return "", fmt.Errorf("%w: invalid integer length in %q", ErrInvalidOrderKey, key)
	}
	return key[:iLen], nil
}

func incrementInteger(x string) (string, bool, error) {
	if err := validateOrderKey(x); err != nil {
		return "", false, err
	}
	head := x[0]
	digs := []byte(x[1:])
	carry := true
	for i := len(digs) - 1; carry && i >= 0; i-- {
		idx, _ := digitIndex(digs[i])
		d := idx + 1
		if d == len(Base62Digits) {
			digs[i] = Base62Digits[0]
		} else {
			digs[i] = Base62Digits[d]
			carry = false
		}
	}
	if !carry {
		return string(head) + string(digs), true, nil
	}
	if head == 'Z' {
		return "a0", true, nil
	}
	if head == 'z' {
		return "", false, nil
	}
	head++
	if head > 'a' {
		digs = append(digs, Base62Digits[0])
	} else {
		digs = digs[:len(digs)-1]
	}
	return string(head) + string(digs), true, nil
}

func decrementInteger(x string) (string, bool, error) {
	if err := validateOrderKey(x); err != nil {
		return "", false, err
	}
	head := x[0]
	digs := []byte(x[1:])
	borrow := true
	for i := len(digs) - 1; borrow && i >= 0; i-- {
		idx, _ := digitIndex(digs[i])
		d := idx - 1
		if d == -1 {
			digs[i] = Base62Digits[len(Base62Digits)-1]
		} else {
			digs[i] = Base62Digits[d]
			borrow = false
		}
	}
	if !borrow {
		return string(head) + string(digs), true, nil
	}
	if head == 'a' {
		return "Z" + string(Base62Digits[len(Base62Digits)-1]), true, nil
	}
	if head == 'A' {
		return "", false, nil
	}
	head--
	if head < 'Z' {
		digs = append(digs, Base62Digits[len(Base62Digits)-1])
	} else {
		digs = digs[:len(digs)-1]
	}
	return string(head) + string(digs), true, nil
}

func midpoint(a, b string) string {
	zero := Base62Digits[0]
	if b != "" && a >= b {
		panic("fractional index midpoint invariant violated: a >= b")
	}
	if (a != "" && a[len(a)-1] == zero) || (b != "" && b[len(b)-1] == zero) {
		panic("fractional index midpoint invariant violated: trailing zero")
	}

	if b != "" {
		n := 0
		for n < len(a) && n < len(b) && a[n] == b[n] {
			n++
		}
		if n == len(a) && n < len(b) && b[n] == zero {
			// Skip zero prefixes cleanly by recursing on suffix
			return b[:n] + string(zero) + midpoint("", b[n+1:])
		}
		if n > 0 {
			for n < len(a) && a[n] == b[n] {
				n++
			}
			return b[:n] + midpoint(a[n:], b[n:])
		}
	}

	digitA := 0
	if a != "" {
		digitA, _ = digitIndex(a[0])
	}
	digitB := len(Base62Digits)
	if b != "" {
		digitB, _ = digitIndex(b[0])
	}

	if digitB-digitA > 1 {
		midDigit := (digitA + digitB + 1) / 2
		return string(Base62Digits[midDigit])
	}

	if b != "" && len(b) > 1 {
		return b[:1]
	}
	var tailA string
	if len(a) > 1 {
		tailA = a[1:]
	}
	return string(Base62Digits[digitA]) + midpoint(tailA, "")
}

// KeyBetween computes a fractional index key strictly between prev and next.
// Either prev or next (or both) may be empty.
func KeyBetween(prev, next string) (string, error) {
	if prev != "" {
		if err := validateOrderKey(prev); err != nil {
			return "", err
		}
	}
	if next != "" {
		if err := validateOrderKey(next); err != nil {
			return "", err
		}
	}
	if prev != "" && next != "" && prev >= next {
		return "", fmt.Errorf("%w: %q >= %q", ErrInvalidKeyOrder, prev, next)
	}

	if prev == "" {
		if next == "" {
			return smallIntegerZero, nil
		}
		ib, err := getIntegerPart(next)
		if err != nil {
			return "", err
		}
		fb := next[len(ib):]
		if ib == "A"+strings.Repeat("0", 26) {
			return ib + midpoint("", fb), nil
		}
		if ib < next {
			return ib, nil
		}
		res, ok, err := decrementInteger(ib)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", fmt.Errorf("%w: fractional index space underflow", ErrInvalidOrderKey)
		}
		return res, nil
	}

	if next == "" {
		ia, err := getIntegerPart(prev)
		if err != nil {
			return "", err
		}
		fa := prev[len(ia):]
		i2, ok, err := incrementInteger(ia)
		if err != nil {
			return "", err
		}
		if !ok {
			return ia + midpoint(fa, ""), nil
		}
		return i2, nil
	}

	ia, err := getIntegerPart(prev)
	if err != nil {
		return "", err
	}
	fa := prev[len(ia):]
	ib, err := getIntegerPart(next)
	if err != nil {
		return "", err
	}
	fb := next[len(ib):]

	if ia == ib {
		return ia + midpoint(fa, fb), nil
	}
	i2, ok, err := incrementInteger(ia)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("%w: integer overflow", ErrInvalidOrderKey)
	}
	if i2 < next {
		return i2, nil
	}
	return ia + midpoint(fa, ""), nil
}

// KeysBetween generates n evenly spaced fractional index keys between prev and next.
func KeysBetween(prev, next string, n int) ([]string, error) {
	if n < 0 {
		return nil, ErrNegativeKeyCount
	}
	if n == 0 {
		return nil, nil
	}
	if n == 1 {
		k, err := KeyBetween(prev, next)
		if err != nil {
			return nil, err
		}
		return []string{k}, nil
	}
	if next == "" {
		res := make([]string, 0, n)
		cur := prev
		for i := 0; i < n; i++ {
			k, err := KeyBetween(cur, "")
			if err != nil {
				return nil, err
			}
			res = append(res, k)
			cur = k
		}
		return res, nil
	}
	if prev == "" {
		rev := make([]string, 0, n)
		cur := next
		for i := 0; i < n; i++ {
			k, err := KeyBetween("", cur)
			if err != nil {
				return nil, err
			}
			rev = append(rev, k)
			cur = k
		}
		for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
			rev[i], rev[j] = rev[j], rev[i]
		}
		return rev, nil
	}

	midIdx := n / 2
	mid, err := KeyBetween(prev, next)
	if err != nil {
		return nil, err
	}
	left, err := KeysBetween(prev, mid, midIdx)
	if err != nil {
		return nil, err
	}
	right, err := KeysBetween(mid, next, n-midIdx-1)
	if err != nil {
		return nil, err
	}
	res := make([]string, 0, n)
	res = append(res, left...)
	res = append(res, mid)
	res = append(res, right...)
	return res, nil
}
