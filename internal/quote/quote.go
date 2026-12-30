// Package quote knows the part of a message that repeats something, such as a
// marked part of an answer. The model reads it, but it is not what the user
// says: it names no file, and nothing is done because of a word in it.
package quote

import "strings"

// Split parts a message after its quote: the lines at the start that begin with
// "> ". quoted+rest is the message.
func Split(message string) (quoted, rest string) {
	at := 0
	for at < len(message) {
		line, _, more := strings.Cut(message[at:], "\n")
		// An empty line of the quote can lose its space on the way.
		if !strings.HasPrefix(line, "> ") && strings.TrimRight(line, " \t\r") != ">" {
			break
		}
		at += len(line)
		if more {
			at++
		}
	}
	return message[:at], message[at:]
}

// Without is what the user says, without the quote. It is "" for a message that
// is only a quote.
func Without(message string) string {
	quoted, rest := Split(message)
	if quoted == "" {
		return message
	}
	return strings.TrimSpace(rest)
}
