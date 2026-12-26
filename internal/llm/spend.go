package llm

import "fmt"

// DayLimitError says that a call was not sent, because of the daily limit of its
// model.
type DayLimitError struct {
	Name         string
	Limit, Spent float64
	Err          error // why the limit could not be checked, or nil
}

func (e *DayLimitError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("the daily limit of %s cannot be checked: %v", e.Name, e.Err)
	}
	return fmt.Sprintf("the daily limit of %s would be passed: $%.2f a day, $%.4f spent today", e.Name, e.Limit, e.Spent)
}

func (e *DayLimitError) Unwrap() error { return e.Err }

// SetSpendGuard installs a check that runs right before each request with the
// model id and the most tokens that the request can use. An error stops the
// call before it is sent; done is called when the request has ended.
func (c *Client) SetSpendGuard(guard func(model string, input, output int) (done func(), err error)) {
	if c == nil {
		return
	}
	c.hookMu.Lock()
	c.spendGuard = guard
	c.hookMu.Unlock()
}

func (c *Client) spending() func(string, int, int) (func(), error) {
	c.hookMu.RLock()
	defer c.hookMu.RUnlock()
	return c.spendGuard
}
