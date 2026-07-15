package domain

import (
	"errors"
	"testing"
)

func TestParseLikertAnchorsAndNumbersAgree(t *testing.T) {
	// "high" and "4" must both map to 4 (acceptance criterion).
	hi, err := ParseLikert("high")
	if err != nil {
		t.Fatalf(`ParseLikert("high"): %v`, err)
	}
	four, err := ParseLikert("4")
	if err != nil {
		t.Fatalf(`ParseLikert("4"): %v`, err)
	}
	if hi != 4 || four != 4 {
		t.Fatalf(`"high"=%d, "4"=%d, want both 4`, hi, four)
	}
}

func TestParseLikertFullScale(t *testing.T) {
	cases := map[string]int{
		"none": 1, "low": 2, "some": 3, "high": 4, "critical": 5,
		"1": 1, "2": 2, "3": 3, "4": 4, "5": 5,
		// case-insensitive and surrounding whitespace tolerated
		"None": 1, "  CRITICAL  ": 5, " 3 ": 3,
	}
	for in, want := range cases {
		got, err := ParseLikert(in)
		if err != nil {
			t.Fatalf("ParseLikert(%q): %v", in, err)
		}
		if got != want {
			t.Fatalf("ParseLikert(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseLikertRejectsBadInput(t *testing.T) {
	for _, in := range []string{"", "   ", "0", "6", "-1", "banana", "highish", "3.5"} {
		if _, err := ParseLikert(in); !errors.Is(err, ErrInvalidLikert) {
			t.Fatalf("ParseLikert(%q) err = %v, want ErrInvalidLikert", in, err)
		}
	}
}

func TestQuestionnaireAsksTwoDrivers(t *testing.T) {
	qs := Questionnaire()
	want := []Driver{DriverImportance, DriverComplexity}
	if len(qs) != len(want) {
		t.Fatalf("Questionnaire has %d questions, want %d", len(qs), len(want))
	}
	for i, d := range want {
		if qs[i].Driver != d {
			t.Fatalf("question[%d].Driver = %v, want %v", i, qs[i].Driver, d)
		}
		if qs[i].Prompt == "" {
			t.Fatalf("question[%d] has an empty prompt", i)
		}
	}
}
