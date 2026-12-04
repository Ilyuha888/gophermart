// AI-log: written by an agent (Claude) from the owner's design; the owner chose the type with its mutex, the two methods and what begins and ends an outage.

package accrual

import "sync"

// outage tells every worker whether the accrual system fails, so that it is logged once.
type outage struct {
	mu sync.Mutex
	on bool
}

// begin reports whether the outage starts with this call.
func (o *outage) begin() bool {
	o.mu.Lock()
	defer o.mu.Unlock()

	started := !o.on
	o.on = true
	return started
}

// end reports whether the outage stops with this call.
func (o *outage) end() bool {
	o.mu.Lock()
	defer o.mu.Unlock()

	stopped := o.on
	o.on = false
	return stopped
}
