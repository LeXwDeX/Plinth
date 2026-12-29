package catalog

// ChatExistingModelWords tell "make a tail for it" (something for a model that
// exists) from "make a chair" (a new model) after one of NewObjectWords (#1465).
// Empty lists change nothing.
type ChatExistingModelWords struct {
	// TargetWords name an existing model anywhere before the word ("给它做一个尾巴",
	// "给它换个颜色，再做一个尾巴"), OpeningTargetWords only where they open its clause
	// ("这个角色做一个披风", but not "参考这个角色做一个机器人"). TrailingTargetWords name
	// it after the word in its clause ("make a tail for it"), AttachedTargetWords
	// anywhere after ("做一个尾巴，加到这个模型上").
	// ClosingTargetWords do so only at the end of the clause: "做一个尾巴给它",
	// but not "做一个机器人给它上色", where they mean the new model.
	TargetWords         []string `json:"target_words,omitempty"`
	OpeningTargetWords  []string `json:"opening_target_words,omitempty"`
	AttachedTargetWords []string `json:"attached_target_words,omitempty"`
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
	// JoiningWords are the ClauseBreakWords that only describe the thing made: a
	// target may follow them ("make a hat with feathers for it").
	JoiningWords []string `json:"joining_words,omitempty"`
	// WholeObjectWords are things whose name has one of StepObjectWords in it
	// ("动作人偶"): the name asks for no step.
	WholeObjectWords []string `json:"whole_object_words,omitempty"`
}
