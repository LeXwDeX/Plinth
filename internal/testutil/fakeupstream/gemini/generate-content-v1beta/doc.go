// Package geminigeneratecontentv1beta is the fake of Google's native
// generateContent API (v1beta) as the dev-test Gemini image gateway serves it
// (issue #1119): the model rides in the path (models/<model>:generateContent),
// the key in the x-goog-api-key header, the picture in an inlineData part.
// It is the fake of the "gemini-generate-content.v1beta" access format; the
// gateway's OpenAI-compatible chat/completions format has its own fake
// (gemini/images-v1).
package geminigeneratecontentv1beta
