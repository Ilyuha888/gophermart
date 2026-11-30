// AI-log: written by an agent (Claude) from the owner's design; the owner chose the test names and the kinds of bad input.

package luhn_test

import (
	"testing"

	"github.com/Ilyuha888/gophermart/internal/luhn"
	"github.com/stretchr/testify/assert"
)

func TestValid_GoodNumber_ReturnsTrue(t *testing.T) {
	tests := []struct {
		name   string
		number string
	}{
		{name: "upload example of the task", number: "12345678903"},
		{name: "list example of the task", number: "9278923470"},
		{name: "doubled digits over 9", number: "79927398713"},
		{name: "long card-like number", number: "4561261212345467"},
		{name: "single zero", number: "0"},
		{name: "leading zeros", number: "0012345678903"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.True(t, luhn.Valid(tt.number))
		})
	}
}

func TestValid_BadNumber_ReturnsFalse(t *testing.T) {
	tests := []struct {
		name   string
		number string
	}{
		{name: "empty", number: ""},
		{name: "check digit off by one", number: "12345678904"},
		{name: "two digits swapped", number: "12345678930"},
		{name: "single nonzero digit", number: "5"},
		{name: "letter inside", number: "1234567a903"},
		{name: "letters only", number: "abc"},
		{name: "letter whose code passes the checksum", number: "12345678C03"},
		{name: "symbol below zero whose code passes the checksum", number: "1234567890#"},
		{name: "space inside", number: "12345 678903"},
		{name: "trailing newline", number: "12345678903\n"},
		{name: "minus sign", number: "-12345678903"},
		{name: "non-ASCII digit", number: "1234567890٣"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.False(t, luhn.Valid(tt.number))
		})
	}
}
