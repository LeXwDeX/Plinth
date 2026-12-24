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
	// MissingModelCorrection hands a card back to the Agent when the text of an
	// option names a model or service its step does not (#1361, #1376): the card
	// would show the price of another one ({options}: the option ids, each with
	// the step.model values its text names). The same card again, or the reply's
	// third ask_choice call, opens. Empty opens it at once.
	MissingModelCorrection string `json:"missing_model_correction,omitempty"`
	// MissingServiceCorrection hands a card back under the same rule when a
	// processing step names no service, its text names none either, and the
	// server cannot tell which of several with different prices would run
	// (#1376; {options} as above). Empty opens it at once.
	MissingServiceCorrection string `json:"missing_service_correction,omitempty"`
	// MismatchCorrection refuses, in the turn that answers a card of this kind
	// on the card, a call of the chosen tool that would run another model, or
	// cost more with its parameters (#1378), than the card showed ({tool}, {option}, {step}: the option's
	// step as JSON, {offering}: the Offering ID the call would have run), and
	// tells the Agent how to go on in the same reply (#1361, #1362, #1376).
	// Nothing is submitted. Empty uses UnchosenRefusal.
	MismatchCorrection string `json:"mismatch_correction,omitempty"`
}
