package catalog

// ChatExistingModelWords tell "make a tail for it" (something for a model that
// exists) from "make a chair" (a new model) after one of NewObjectWords (#1465).
// Empty lists change nothing.
type ChatExistingModelWords struct {
	// TargetWords name an existing model before the word in the same clause
	// ("给它做一个尾巴"); TrailingTargetWords do so after it ("make a tail for it").
	// ClosingTargetWords do so only at the end of the clause: "做一个尾巴给它",
	// but not "做一个机器人给它上色", where they mean the new model.
	TargetWords         []string `json:"target_words,omitempty"`
	TrailingTargetWords []string `json:"trailing_target_words,omitempty"`
	ClosingTargetWords  []string `json:"closing_target_words,omitempty"`
	// LookalikeWords only look like the start of a target ("因为它", "现在这个").
	LookalikeWords []string `json:"lookalike_words,omitempty"`
	// OtherTargetWords name something that is no model. They count at the end of
	// what the target names, where its noun is: "给这个游戏" is for no model,
	// "给这个游戏角色" is. FillerWords after the noun are left out ("给这个游戏先").
	OtherTargetWords []string `json:"other_target_words,omitempty"`
	FillerWords      []string `json:"filler_words,omitempty"`
	// PhraseEndWords come after the noun in English: "for this game in cartoon
	// style" is for the game.
	PhraseEndWords []string `json:"phrase_end_words,omitempty"`
	// AgainWords are the ClauseBreakWords that may also only mean "one more"
	// ("给这个角色再做一个披风"): they end the clause only after a step ("给它换贴图再做一把椅子").
	AgainWords []string `json:"again_words,omitempty"`
	// JoiningWords are the ClauseBreakWords that only describe the thing made: a
	// target may follow them ("make a hat with feathers for it").
	JoiningWords []string `json:"joining_words,omitempty"`
	// WholeObjectWords are things whose name has one of StepObjectWords in it
	// ("动作人偶"): the name asks for no step.
	WholeObjectWords []string `json:"whole_object_words,omitempty"`
}
