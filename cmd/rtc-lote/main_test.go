package main

import "testing"

func TestBRL(t *testing.T) {
	casos := map[string]string{
		"0.00":       "0,00",
		"5.5":        "5,5",
		"1234.56":    "1.234,56",
		"881632.76":  "881.632,76",
		"1234567.89": "1.234.567,89",
		"-1234.50":   "-1.234,50",
		"999.99":     "999,99",
		"1000000.00": "1.000.000,00",
	}
	for in, want := range casos {
		if got := brl(in); got != want {
			t.Errorf("brl(%q) = %q, quer %q", in, got, want)
		}
	}
}
