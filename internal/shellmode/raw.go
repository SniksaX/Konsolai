package shellmode

import "golang.org/x/term"

func makeRaw(fd int) (*term.State, error) {
	return term.MakeRaw(fd)
}

func restore(fd int, t *term.State) {
	if t == nil {
		return
	}
	_ = term.Restore(fd, t)
}
