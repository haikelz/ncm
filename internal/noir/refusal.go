package noir

import "fmt"

// Refusal is a request that NCM turns down. Its reason is written for the person using NCM, so
// it is the only error text that may reach the page as it is.
type Refusal struct {
	Reason string
}

func (r *Refusal) Error() string {
	return r.Reason
}

func Refuse(format string, args ...any) error {
	return &Refusal{
		Reason: fmt.Sprintf(format, args...),
	}
}
