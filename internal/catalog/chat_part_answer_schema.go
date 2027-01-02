package catalog

// ChatPartAnswerWords read the person's answer about a part of a split model.
type ChatPartAnswerWords struct {
	// PartWords name a part beside its number ("部件 3", "第 3 个部件").
	// FollowWords may come after "第 3 个" in an answer ("第 3 个吧"); any other
	// word there is what is counted ("第 3 个方案") and names no part.
	PartWords   []string `json:"part_words,omitempty"`
	FollowWords []string `json:"follow_words,omitempty"`
	// NegationWords decline the number before or after them; TurnWords after an
	// earlier number end that ("不要 1 号用 3 号"). QuestionWords only ask about it.
	NegationWords []string `json:"negation_words,omitempty"`
	TurnWords     []string `json:"turn_words,omitempty"`
	QuestionWords []string `json:"question_words,omitempty"`
	// AllWords pick every part when the question was about the whole model;
	// WholeWords do so after a question about one part too.
	AllWords   []string `json:"all_words,omitempty"`
	WholeWords []string `json:"whole_words,omitempty"`
	// RefusalWords are a first clause that says no; RefusalOpenings start one.
	RefusalWords    []string `json:"refusal_words,omitempty"`
	RefusalOpenings []string `json:"refusal_openings,omitempty"`
	PartRequestWords
}

// PartRequestWords tell a no or a question that stands beside a request for a
// step from one that declines the part (#1487, #1490): "不要改形状给 3 号换贴图",
// "3 号不要金属感，换成木纹", "3 号不对，重新贴图". Each list is optional; without
// them such a sentence asks first.
type PartRequestWords struct {
	// KeptVerbs and then KeptWords or OtherWords are what a no before the part
	// leaves alone ("动" "其他部件", "改" "形状"). OtherWords are the other parts, or
	// turn to one. PartTurns then turn the clause to the part ("只换 3 号的贴图").
	KeptVerbs  []string `json:"kept_verbs,omitempty"`
	KeptWords  []string `json:"kept_words,omitempty"`
	OtherWords []string `json:"other_words,omitempty"`
	PartTurns  []string `json:"part_turns,omitempty"`
	// LookWords are looks and materials; one of LookNegations before it says how
	// the part should look ("不要金属感"). VerdictWords are the negations that judge
	// a result. Both decline the part only when no request follows.
	LookWords     []string `json:"look_words,omitempty"`
	LookNegations []string `json:"look_negations,omitempty"`
	VerdictWords  []string `json:"verdict_words,omitempty"`
	// RedoWords ask for a step again and count like model_step_words. ChangeWords
	// ("换成") may name another part, so a look must follow them. LeadWords may
	// stand before the request and TailWords after it; any other word there leaves
	// it unclear.
	RedoWords   []string `json:"redo_words,omitempty"`
	ChangeWords []string `json:"change_words,omitempty"`
	LeadWords   []string `json:"lead_words,omitempty"`
	TailWords   []string `json:"tail_words,omitempty"`
	// StateQuestions are the QuestionWords about how the part is, after which a
	// request in the next clause counts. OutcomeWords after a step ask what it
	// would do ("换贴图会变形吗") and request nothing.
	StateQuestions []string `json:"state_questions,omitempty"`
	OutcomeWords   []string `json:"outcome_words,omitempty"`
	WithdrawnWords
}

// WithdrawnWords read a request for a step, on a part or a whole model, that the
// person takes back or sets a condition on (#1497). Without the first two lists
// such a request runs.
type WithdrawnWords struct {
	// WithdrawWords after a request take it back until another one follows
	// ("给 3 号换贴图，先别"). ConditionWords make it wait for the person wherever
	// they stand ("先报价，再换贴图", "…，多少钱？"). HoldLeads may come before either.
	// WaiveWords right before or after one leave the request as it is
	// ("不管多少钱", "多少钱都行", "暂停键").
	WithdrawWords  []string `json:"withdraw_words,omitempty"`
	ConditionWords []string `json:"condition_words,omitempty"`
	HoldLeads      []string `json:"hold_leads,omitempty"`
	WaiveWords     []string `json:"waive_words,omitempty"`
	// PriceWords ask for the price when a clause says nothing else ("价格？") (#1501).
	PriceWords []string `json:"price_words,omitempty"`
	// PriceRemarks in a no may only be a remark before one of AgreeWords ("有点贵，
	// 换吧"). TellWords behind "后" ask to hear of the result ("换贴图后告诉我一声").
	PriceRemarks []string `json:"price_remarks,omitempty"`
	AgreeWords   []string `json:"agree_words,omitempty"`
	TellWords    []string `json:"tell_words,omitempty"`
	// CalledStepWords name a step of process_model by its id, so that a yes wanted
	// before a later step ("减面，绑骨之前跟我确认") leaves the called one alone.
	CalledStepWords map[string][]string `json:"called_step_words,omitempty"`
}

// lists are the word lists by the name they have in the Catalog.
func (words ChatPartAnswerWords) lists() map[string][]string {
	lists := map[string][]string{
		"part_words": words.PartWords, "follow_words": words.FollowWords, "negation_words": words.NegationWords,
		"turn_words": words.TurnWords, "question_words": words.QuestionWords, "all_words": words.AllWords,
		"whole_words": words.WholeWords, "refusal_words": words.RefusalWords, "refusal_openings": words.RefusalOpenings,
		"kept_verbs": words.KeptVerbs, "kept_words": words.KeptWords, "other_words": words.OtherWords,
		"part_turns": words.PartTurns, "look_words": words.LookWords, "look_negations": words.LookNegations, "tail_words": words.TailWords, "verdict_words": words.VerdictWords, "redo_words": words.RedoWords,
		"change_words": words.ChangeWords, "lead_words": words.LeadWords, "state_questions": words.StateQuestions,
		"outcome_words": words.OutcomeWords, "withdraw_words": words.WithdrawWords, "condition_words": words.ConditionWords,
		"hold_leads": words.HoldLeads, "waive_words": words.WaiveWords, "price_words": words.PriceWords,
		"price_remarks": words.PriceRemarks, "agree_words": words.AgreeWords, "tell_words": words.TellWords,
	}
	for step, names := range words.CalledStepWords {
		lists["called_step_words."+step] = names
	}
	return lists
}
