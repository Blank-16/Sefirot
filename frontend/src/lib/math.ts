import type { GraphSettings, MacroDefinition } from "./types";

export const DEFAULT_MATH_MACROS: Record<string, MacroDefinition> = {
  R: "\\mathbb{R}",
  N: "\\mathbb{N}",
  Z: "\\mathbb{Z}",
  Q: "\\mathbb{Q}",
  E: "\\mathbb{E}",
  Var: "\\operatorname{Var}",
  Cov: "\\operatorname{Cov}",
  Tr: "\\operatorname{Tr}",
  dd: "\\,\\mathrm{d}",
  norm: ["\\left\\lVert #1 \\right\\rVert", 1],
};

export interface MathSymbolEntry {
  symbol: string;
  glyph: string;
  label: string;
}

export const MATH_SYMBOLS: MathSymbolEntry[] = [
  { symbol: "\\alpha", glyph: "α", label: "alpha" },
  { symbol: "\\beta", glyph: "β", label: "beta" },
  { symbol: "\\gamma", glyph: "γ", label: "gamma" },
  { symbol: "\\Delta", glyph: "Δ", label: "Delta" },
  { symbol: "\\Omega", glyph: "Ω", label: "Omega" },
  { symbol: "\\partial", glyph: "∂", label: "partial derivative" },
  { symbol: "\\nabla", glyph: "∇", label: "nabla gradient" },
  { symbol: "\\hbar", glyph: "ℏ", label: "reduced Planck constant" },
  { symbol: "\\otimes", glyph: "⊗", label: "tensor product" },
  { symbol: "\\mathbb{R}", glyph: "ℝ", label: "real numbers" },
  { symbol: "\\mathcal{L}", glyph: "ℒ", label: "Lagrangian" },
  { symbol: "\\infty", glyph: "∞", label: "infinity" },
  { symbol: "\\forall", glyph: "∀", label: "for all" },
  { symbol: "\\exists", glyph: "∃", label: "there exists" },
  { symbol: "\\approx", glyph: "≈", label: "approximately" },
  { symbol: "\\neq", glyph: "≠", label: "not equal" },
  { symbol: "\\rightarrow", glyph: "→", label: "right arrow" },
  { symbol: "\\equiv", glyph: "≡", label: "equivalent" },
  { symbol: "\\times", glyph: "×", label: "multiplication" },
  { symbol: "\\cdot", glyph: "·", label: "dot product" },
];

export type DocumentTemplateKey = "paper" | "review" | "math" | "lab";

export interface DocumentTemplate {
  key: DocumentTemplateKey;
  label: string;
  description: string;
  content: string;
}

export const DOCUMENT_TEMPLATES: Record<DocumentTemplateKey, DocumentTemplate> = {
  paper: {
    key: "paper",
    label: "Research paper",
    description: "Structured manuscript with abstract, methodology, equations, and results.",
    content: `# Research Paper Title

**Authors:**  
**Date:**  
**Keywords:**  

## Abstract

Summarize the problem, approach, principal results, and implications.

## 1. Introduction

### Problem statement

### Research questions and contributions

## 2. Related Work

## 3. Background and Notation

Define symbols, assumptions, and terminology before using them.

## 4. Methodology

### Model / experimental setup

### Governing equations

\\begin{equation}
  \\mathcal{L}(\\theta) = \\frac{1}{N}\\sum_{i=1}^{N} \\ell(f_\\theta(x_i), y_i)
  \\label{eq:objective}
\\end{equation}

Refer to Equation \\eqref{eq:objective} in the text.

## 5. Results

| Experiment | Metric | Result |
|---|---:|---:|
| Baseline |  |  |

## 6. Discussion

## 7. Limitations

## 8. Conclusion

## References

`,
  },
  review: {
    key: "review",
    label: "Literature review",
    description: "Thematic synthesis with inclusion criteria and comparative evidence table.",
    content: `# Literature Review: Topic

**Scope:**  
**Search date:**  
**Databases / sources:**  

## Research question

## Inclusion and exclusion criteria

## Search strategy

## Thematic synthesis

### Theme 1

### Theme 2

## Comparative evidence

| Study | Method | Dataset / sample | Main finding | Limitation |
|---|---|---|---|---|
|  |  |  |  |  |

## Conflicting findings

## Research gaps

## Open questions

## References

`,
  },
  math: {
    key: "math",
    label: "Mathematical notes",
    description: "Definitions, theorem statement, aligned derivation, and proof scaffold.",
    content: `# Mathematical Notes: Topic

## Definitions and notation

- **Definition 1.**  

## Main result

**Theorem 1.** State the precise assumptions and conclusion.

$$
  \\begin{aligned}
    f(x) &= \\cdots \\\\
    &= \\cdots
  \\end{aligned}
$$

## Proof

1. State the starting assumptions.
2. Show each transformation and justify it.
3. Conclude explicitly.

**Corollary 1.**  

## Examples and counterexamples

## Computational verification

## References

`,
  },
  lab: {
    key: "lab",
    label: "Laboratory report",
    description: "Experiment protocol with data table, analysis equation, and error analysis.",
    content: `# Laboratory Report: Experiment

**Date:**  
**Researcher(s):**  
**Instrument / software:**  

## Objective

## Hypothesis

## Theory

## Materials and methods

## Data

| Trial | Independent variable | Measurement | Uncertainty |
|---:|---:|---:|---:|
| 1 |  |  |  |

## Analysis

$$
  \\bar{x} = \\frac{1}{n}\\sum_{i=1}^{n}x_i
$$

## Results and figures

## Error analysis

## Conclusion

## Reproducibility notes

`,
  },
};

export const DEFAULT_GRAPH_SETTINGS: Required<GraphSettings> = {
  scope: "global",
  depth: 1,
  showTags: false,
  showOrphans: true,
  arrows: false,
  textFade: 0.5,
  nodeSize: 1,
  linkWidth: 1,
  centerForce: 0.3,
  repelForce: 8,
  linkForce: 0.6,
  linkDistance: 60,
};

export const GRAPH_LIMITS: Record<
  Exclude<keyof GraphSettings, "scope" | "showTags" | "showOrphans" | "arrows">,
  readonly [number, number]
> = {
  depth: [1, 4],
  textFade: [0, 2],
  nodeSize: [0.4, 2.5],
  linkWidth: [0.3, 3],
  centerForce: [0, 1],
  repelForce: [0, 20],
  linkForce: [0, 1],
  linkDistance: [10, 250],
};

export function mergeMathMacros(
  custom?: Record<string, MacroDefinition> | null,
): Record<string, MacroDefinition> {
  return { ...DEFAULT_MATH_MACROS, ...(custom ?? {}) };
}
