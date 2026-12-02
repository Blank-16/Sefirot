// Package mathsearch makes mathematical notation searchable. The default FTS5
// tokenizer drops symbols such as the nabla and integral signs and treats Greek
// letters and their LaTeX commands as unrelated words; this package maps both to
// shared plain-word names.
package mathsearch

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

var symbolNames = map[rune][]string{
	'α': {"alpha"}, 'β': {"beta"}, 'γ': {"gamma"}, 'δ': {"delta"}, 'ε': {"epsilon"}, 'ζ': {"zeta"}, 'η': {"eta"}, 'θ': {"theta"},
	'ι': {"iota"}, 'κ': {"kappa"}, 'λ': {"lambda"}, 'μ': {"mu"}, 'ν': {"nu"}, 'ξ': {"xi"}, 'π': {"pi"}, 'ρ': {"rho"}, 'σ': {"sigma"},
	'τ': {"tau"}, 'υ': {"upsilon"}, 'φ': {"phi"}, 'χ': {"chi"}, 'ψ': {"psi"}, 'ω': {"omega"},
	'Γ': {"gamma"}, 'Δ': {"delta"}, 'Θ': {"theta"}, 'Λ': {"lambda"}, 'Ξ': {"xi"}, 'Π': {"pi"}, 'Σ': {"sigma"}, 'Φ': {"phi"}, 'Ψ': {"psi"}, 'Ω': {"omega"},
	'∇': {"nabla", "gradient"}, '∂': {"partial"}, '∫': {"int", "integral"}, '∮': {"oint", "integral"}, '∑': {"sum", "summation"}, '∏': {"prod", "product"},
	'√': {"sqrt", "root"}, '∞': {"infty", "infinity"}, '±': {"pm"}, '×': {"times"}, '⋅': {"cdot"}, '·': {"cdot"},
	'≤': {"leq", "le"}, '≥': {"geq", "ge"}, '≠': {"neq", "ne"}, '≈': {"approx"}, '≡': {"equiv"}, '∼': {"sim"}, '∝': {"propto"},
	'∈': {"in", "element"}, '∉': {"notin"}, '⊂': {"subset"}, '⊆': {"subseteq"}, '∪': {"cup", "union"}, '∩': {"cap", "intersection"},
	'∀': {"forall"}, '∃': {"exists"}, '∅': {"emptyset", "varnothing"}, '→': {"rightarrow", "to"}, '←': {"leftarrow"}, '⇒': {"implies", "rightarrow"}, '⇔': {"iff"},
	'ℝ': {"mathbb", "reals"}, 'ℂ': {"mathbb", "complex"}, 'ℕ': {"mathbb", "naturals"}, 'ℤ': {"mathbb", "integers"}, 'ℚ': {"mathbb", "rationals"},
	'ℏ': {"hbar"}, '⟨': {"langle", "bra"}, '⟩': {"rangle", "ket"}, '⊗': {"otimes"}, '⊕': {"oplus"}, '∧': {"wedge", "land"}, '∨': {"vee", "lor"},
	'¬': {"neg", "lnot"}, '⊥': {"perp"}, '∥': {"parallel"}, '†': {"dagger"}, '°': {"degree"},
}

// byCommand maps every command or synonym name to all shared names for that concept.
var byCommand = func() map[string][]string {
	m := map[string][]string{}
	seen := map[string]map[string]struct{}{}
	add := func(k, v string) {
		if seen[k] == nil {
			seen[k] = map[string]struct{}{}
		}
		if _, ok := seen[k][v]; !ok {
			seen[k][v] = struct{}{}
			m[k] = append(m[k], v)
		}
	}
	for _, names := range symbolNames {
		for _, key := range names {
			if key == "mathbb" {
				continue
			}
			for _, n := range names {
				add(key, n)
			}
		}
	}
	add("mathbb", "mathbb")
	for k := range m {
		sort.Strings(m[k])
	}
	return m
}()

var commandRE = regexp.MustCompile(`\\([A-Za-z]{2,24})`)

func truncateWordsUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	if sp := strings.LastIndexByte(s[:cut], ' '); sp > 0 {
		cut = sp
	}
	return s[:cut]
}

// Tokens returns plain-word names for every mathematical symbol and LaTeX command in text.
func Tokens(text string) string {
	seen := map[string]struct{}{}
	for _, r := range text {
		for _, n := range symbolNames[r] {
			seen[n] = struct{}{}
		}
	}
	for _, m := range commandRE.FindAllStringSubmatch(text, -1) {
		name := strings.ToLower(m[1])
		seen[name] = struct{}{}
		for _, n := range byCommand[name] {
			seen[n] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for t := range seen {
		out = append(out, t)
	}
	sort.Strings(out)
	return truncateWordsUTF8(strings.Join(out, " "), 4000)
}

func isMathSeparator(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '\\', '+', '=', '/', '*', '^', '(', ')', '[', ']', '{', '}', ',', ';':
		return true
	}
	return false
}

func isASCIIWordRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// ExpandTerm turns a query term containing symbols or LaTeX commands into the
// plain words used by the index. Terms without notation are returned unchanged.
func ExpandTerm(term string) string {
	terms := ExpandTerms(term)
	if len(terms) == 0 {
		return ""
	}
	if !strings.ContainsRune(term, '\\') && !hasSymbolOrSeparator(term) {
		return term
	}
	return strings.Join(terms, " ")
}

func hasSymbolOrSeparator(term string) bool {
	runes := []rune(term)
	for i, r := range runes {
		if _, ok := symbolNames[r]; ok {
			return true
		}
		if isMathSeparator(r) {
			return true
		}
		if r == '-' && !(i > 0 && i+1 < len(runes) && isASCIIWordRune(runes[i-1]) && isASCIIWordRune(runes[i+1])) {
			return true
		}
	}
	return false
}

// ExpandTerms splits a query term into individual normalized tokens, expanding
// math symbols and stripping backslashes everywhere in the term. Hyphenated words
// like non-linear stay intact. Bare backslashes yield no tokens.
func ExpandTerms(term string) []string {
	runes := []rune(term)
	var b strings.Builder
	for i, r := range runes {
		if names, ok := symbolNames[r]; ok {
			b.WriteByte(' ')
			b.WriteString(names[0])
			b.WriteByte(' ')
			continue
		}
		if isMathSeparator(r) {
			b.WriteByte(' ')
			continue
		}
		if r == '-' && !(i > 0 && i+1 < len(runes) && isASCIIWordRune(runes[i-1]) && isASCIIWordRune(runes[i+1])) {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	fields := strings.Fields(b.String())
	if len(fields) == 0 {
		return nil
	}
	return fields
}

// Synonyms returns the known plain-word synonyms for a math token, including itself.
func Synonyms(token string) []string {
	key := strings.ToLower(strings.TrimSpace(token))
	if key == "" {
		return nil
	}
	syns := byCommand[key]
	if len(syns) == 0 {
		return []string{key}
	}
	out := make([]string, len(syns))
	copy(out, syns)
	return out
}
