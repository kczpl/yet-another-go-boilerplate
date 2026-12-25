// Package chat answers one question at a time without a conversation history.
package chat

// ValidationError is rejected user input. Its text is safe to show to
// users, so handlers send it directly to the client.
type ValidationError string

func (e ValidationError) Error() string { return string(e) }
