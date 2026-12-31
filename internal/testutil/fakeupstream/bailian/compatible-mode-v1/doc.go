// Package bailiancompatv1 is the fake of Alibaba Cloud Model Studio's (Bailian)
// OpenAI-compatible image route for Qwen-Image 3.5 (#1480). Three answers were
// observed on 2026-12-31 through a model gateway whose upstream is Model Studio
// (testdata, provenance derived): a transparent text-to-image, a consistent
// edit and the refusal of both options together. Every other answer is
// constructed from the official pages read on the same day; the official
// address itself was never called.
package bailiancompatv1
