// Package authorizes decides whether an action is allowed, using the policy
// methods marked with authorizes.It.  The Required filter enforces one before a
// handler runs, and denies when there is no policy.
package authorizes
