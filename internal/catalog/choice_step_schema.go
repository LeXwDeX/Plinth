package catalog

// ChatChoiceStepSchema is choice.kinds[].step (#549): the words the server
// returns to the Agent when an option or a turn goes beyond one chosen step.
type ChatChoiceStepSchema struct {
	// OneStepRefusal refuses a card whose option names more than one step
	// ({option}: the option id). Nothing is stored.
	OneStepRefusal string `json:"one_step_refusal"`
	// UnchosenRefusal refuses, in the turn that answers a card of this kind on
	// the card, a paid step the chosen option does not name, or a second run of
	// the one it names ({tool}: the refused tool, {option}: the chosen option's
	// label). Nothing is submitted and nothing is charged.
	UnchosenRefusal string `json:"unchosen_refusal"`
	// MissingStepCorrection answers the reply's first ask_choice call when no
	// option of the card names a step or carries an action (#1202): the Agent
	// may have left out the step of a paid option, which would then run nothing
	// when picked. Nothing is stored; the reply's next ask_choice call opens the
	// card, with or without steps. Empty (historical Catalogs) opens such a card
	// at once.
	MissingStepCorrection string `json:"missing_step_correction,omitempty"`
}
