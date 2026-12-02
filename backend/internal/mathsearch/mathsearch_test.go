package mathsearch

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTokensCoverSymbolsAndCommands(t *testing.T) {
	got := Tokens(`The gradient ∇f and \alpha with ∫ f dx, ψ, \mathbb{R}`)
	for _, want := range []string{"nabla", "gradient", "alpha", "int", "integral", "psi", "mathbb"} {
		if !strings.Contains(" "+got+" ", " "+want+" ") {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(" "+got+" ", " complex ") {
		t.Errorf("\\mathbb{R} must not pull unrelated synonym 'complex': %q", got)
	}
	if Tokens("plain prose only") != "" {
		t.Error("prose must produce no math tokens")
	}
}

func TestTokensPreserveSynonymsAndTruncateSafely(t *testing.T) {
	got := Tokens(`\gradient`)
	if !strings.Contains(" "+got+" ", " nabla ") || !strings.Contains(" "+got+" ", " gradient ") {
		t.Fatalf("expected gradient synonyms in %q", got)
	}
	syns := Synonyms("integral")
	wantSyns := []string{"int", "integral", "oint"}
	if !reflect.DeepEqual(syns, wantSyns) {
		t.Fatalf("Synonyms(integral) = %v, want sorted %v", syns, wantSyns)
	}
	var many strings.Builder
	for i := 0; i < 600; i++ {
		many.WriteString(`\cmd`)
		many.WriteString(strings.Repeat("a", 8))
		many.WriteByte('0' + byte(i%10))
		many.WriteByte('a' + byte((i/10)%26))
		many.WriteByte('a' + byte((i/260)%26))
		many.WriteByte(' ')
	}
	truncated := Tokens(many.String())
	if len(truncated) > 4000 {
		t.Fatalf("Tokens exceeded 4000 bytes: %d", len(truncated))
	}
	if !utf8.ValidString(truncated) {
		t.Fatal("truncated Tokens is not valid UTF-8")
	}
	if truncated != truncateWordsUTF8(truncated, 4000) {
		t.Fatal("truncation should align cleanly on word boundary")
	}
}

func TestExpandTerm(t *testing.T) {
	cases := map[string]string{
		"∇":            "nabla",
		"α":            "alpha",
		`\nabla`:       "nabla",
		"∇f":           "nabla f",
		"plain":        "plain",
		`\`:            "",
		`\\`:           "",
		`a\nabla`:      "a nabla",
		`\alpha+\beta`: "alpha beta",
		"α+β":          "alpha beta",
		"non-linear":   "non-linear",
		"α-β":          "alpha beta",
	}
	for in, want := range cases {
		if got := ExpandTerm(in); got != want {
			t.Errorf("ExpandTerm(%q) = %q, want %q", in, got, want)
		}
	}
	if got := ExpandTerms("α+β"); !reflect.DeepEqual(got, []string{"alpha", "beta"}) {
		t.Fatalf("ExpandTerms(α+β) = %#v", got)
	}
	if got := ExpandTerms("non-linear"); !reflect.DeepEqual(got, []string{"non-linear"}) {
		t.Fatalf("ExpandTerms(non-linear) = %#v", got)
	}
	if got := ExpandTerms("α-β"); !reflect.DeepEqual(got, []string{"alpha", "beta"}) {
		t.Fatalf("ExpandTerms(α-β) = %#v", got)
	}
	if got := ExpandTerms(`\`); got != nil {
		t.Fatalf("ExpandTerms(\\) = %#v, want nil", got)
	}
}
