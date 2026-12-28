package book

type Outcome string

const (
	Done     Outcome = "done"
	NeedsYou Outcome = "needs_you"
)

type Result struct {
	Outcome Outcome
	Message string
}
