package catalog

import (
	"regexp"
	"strings"
	"testing"
)

// #1485: people read the rules' messages when a step is refused, so they carry
// no address and no date somebody read a page on.
func TestInputRuleMessagesAreWrittenForPeople1485(t *testing.T) {
	product, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	notes := regexp.MustCompile(`https?://|\d{4}-\d{2}-\d{2}`)
	english := product.Application().Localization.Bundles["en"].OfferingTexts
	exclusive := 0
	for _, offering := range product.List("") {
		for _, rule := range offering.InputRules {
			if notes.MatchString(rule.Message) || notes.MatchString(english[rule.Message]) {
				t.Errorf("%s: %q / %q", offering.ID, rule.Message, english[rule.Message])
			}
			if strings.HasPrefix(rule.Message, "贴图提示词和纹理参考图不能同时使用") {
				exclusive++
				if !strings.HasPrefix(english[rule.Message], "A texture prompt and a texture reference image cannot be used together") {
					t.Errorf("%s: English = %q", offering.ID, english[rule.Message])
				}
			}
		}
	}
	if exclusive == 0 {
		t.Error("no Offering refuses a texture prompt with a texture picture")
	}
}
