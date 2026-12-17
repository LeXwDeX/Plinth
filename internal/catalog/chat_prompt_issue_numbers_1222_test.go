package catalog_test

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// #1222: Issue numbers are notes for the people who maintain the Schema. The
// texts under application.chat are sent to the chat model or shown in the
// conversation; the model cannot use a number such as "#242" and may repeat it
// to the person. The same holds for their translations.

// chatTextIssueNumber matches "#" followed by two to five digits. A following
// hexadecimal character rules the match out, so colour values such as
// "#ffffff" or "#1a2b3c" are not taken for Issue numbers.
var chatTextIssueNumber = regexp.MustCompile(`(#[0-9]{2,5})(?:[^0-9A-Fa-f]|$)`)

func issueNumbersIn(text string) []string {
	var found []string
	for _, match := range chatTextIssueNumber.FindAllStringSubmatch(text, -1) {
		found = append(found, match[1])
	}
	return found
}

func TestChatTextIssueNumberPatternSparesColourValues(t *testing.T) {
	for text, want := range map[string]int{
		"候选（#242）：只有用户明确要求制作计划时才用":              1,
		"发散与收敛（#242/#360、#873）":                 3,
		"checked by the 3D input gate of #245.": 1,
		"see #1222":                             1,
		"#ffffff":                               0,
		"#FF8A00 on #f2f2f2":                    0,
		"#1a2b3c":                               0,
		"#123456":                               0,
		"#12ab56":                               0,
		"option #1 of 3":                        0,
	} {
		if got := issueNumbersIn(text); len(got) != want {
			t.Errorf("%q: found %v, want %d Issue numbers", text, got, want)
		}
	}
}

// eachCatalogString calls visit for every string value below value, with the
// JSON path that leads to it.
func eachCatalogString(path string, value any, visit func(path, text string)) {
	switch typed := value.(type) {
	case string:
		visit(path, typed)
	case []any:
		for index, item := range typed {
			eachCatalogString(fmt.Sprintf("%s[%d]", path, index), item, visit)
		}
	case map[string]any:
		for key, item := range typed {
			eachCatalogString(path+"."+key, item, visit)
		}
	}
}

func TestChatTextsAndTheirTranslationsCarryNoIssueNumbers(t *testing.T) {
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Application struct {
			Chat         any `json:"chat"`
			Localization struct {
				Bundles map[string]struct {
					Fields map[string]string `json:"fields"`
				} `json:"bundles"`
			} `json:"localization"`
		} `json:"application"`
	}
	if err := json.Unmarshal(source, &document); err != nil {
		t.Fatal(err)
	}

	var offenders []string
	chatTexts := 0
	eachCatalogString("application.chat", document.Application.Chat, func(path, text string) {
		chatTexts++
		if found := issueNumbersIn(text); len(found) > 0 {
			offenders = append(offenders, fmt.Sprintf("%s: %s", path, strings.Join(found, " ")))
		}
	})
	translations := 0
	for locale, bundle := range document.Application.Localization.Bundles {
		for field, text := range bundle.Fields {
			if !strings.HasPrefix(field, "chat.") {
				continue
			}
			translations++
			if found := issueNumbersIn(text); len(found) > 0 {
				offenders = append(offenders, fmt.Sprintf("localization.bundles.%s.fields[%s]: %s",
					locale, field, strings.Join(found, " ")))
			}
		}
	}
	// A moved section must fail here instead of passing with nothing scanned.
	if chatTexts == 0 || translations == 0 {
		t.Fatalf("scanned %d chat texts and %d chat translations, want both above zero", chatTexts, translations)
	}
	sort.Strings(offenders)
	for _, offender := range offenders {
		t.Errorf("an Issue number is sent with the chat text %s", offender)
	}
}
