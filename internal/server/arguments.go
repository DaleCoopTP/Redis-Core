package server

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

var (
	errWrongType    = resp.Error("WRONGTYPE Operation against a key holding the wrong kind of value")
	errAuthRequired = resp.Error("NOAUTH Authentication required.")
	errReadOnly     = resp.Error("READONLY You can't write against a read only replica.")
	errSyntax       = errors.New("syntax error")
	errNotInteger   = errors.New("value is not an integer or out of range")
	errNotFloat     = errors.New("value is not a valid float")
)

func wrongArguments(name string) error {
	return fmt.Errorf("wrong number of arguments for '%s' command", name)
}

func parseInteger(text string) (int64, error) {
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, errNotInteger
	}
	return number, nil
}

func parseIntegerPair(first, second string) (int64, int64, error) {
	firstNumber, err := parseInteger(first)
	if err != nil {
		return 0, 0, err
	}
	secondNumber, err := parseInteger(second)
	return firstNumber, secondNumber, err
}

func parseFloat(text string) (float64, error) {
	number, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(number) {
		return 0, errNotFloat
	}
	return number, nil
}

func parseMillisecondsTimeout(text string) (time.Duration, error) {
	milliseconds, err := strconv.ParseInt(text, 10, 64)
	if err != nil || milliseconds > math.MaxInt64/int64(time.Millisecond) {
		return 0, errors.New("timeout is not an integer or out of range")
	}
	if milliseconds < 0 {
		return 0, errors.New("timeout is negative")
	}
	return time.Duration(milliseconds) * time.Millisecond, nil
}

func parseSecondsTimeout(text string) (time.Duration, error) {
	seconds, err := strconv.ParseFloat(text, 64)
	nanoseconds := math.Ceil(seconds * float64(time.Second))
	if err != nil || math.IsNaN(seconds) || math.Abs(nanoseconds) >= math.MaxInt64 {
		return 0, errors.New("timeout is not a float or out of range")
	}
	if seconds < 0 {
		return 0, errors.New("timeout is negative")
	}
	return time.Duration(nanoseconds), nil
}

func resolveRange(start, stop int64, size int) (first, end int) {
	length := int64(size)
	if start < 0 {
		start = max(start+length, 0)
	}
	if stop < 0 {
		stop += length
	}
	stop = min(stop, length-1)
	if start > stop {
		return 0, 0
	}
	return int(start), int(stop) + 1
}
