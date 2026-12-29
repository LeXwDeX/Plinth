package catalog

// ChatExistingModelWords tell "make a tail for it" (something for a model that
// exists) from "make a chair" (a new model) after one of NewObjectWords (#1465).
// Empty lists change nothing.
type ChatExistingModelWords struct {
	// TargetWords name an existing model before the word in the same clause
	// ("给它做一个尾巴"); TrailingTargetWords do so after it ("make a tail for it").
	TargetWords         []string `json:"target_words,omitempty"`
	TrailingTargetWords []string `json:"trailing_target_words,omitempty"`
	// OtherTargetWords right after a target name something that is no model
	// ("给这个" + "游戏"), so the target does not count.
	OtherTargetWords []string `json:"other_target_words,omitempty"`
	// AgainWords are the ClauseBreakWords that may also only mean "one more"
	// ("给这个角色再做一个披风"): they end the clause only after a step ("给它换贴图再做一把椅子").
	AgainWords []string `json:"again_words,omitempty"`
	// WholeObjectWords are things whose name has one of StepObjectWords in it
	// ("动作人偶"): the name asks for no step.
	WholeObjectWords []string `json:"whole_object_words,omitempty"`
}
