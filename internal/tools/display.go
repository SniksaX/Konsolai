package tools

import (
	"bytes"
	"io"
)

const lineLimit = 60

type LineLimiter struct {
	out     io.Writer
	shown   int
	hidden  int
	pending []byte
	limit   int
}

func NewLineLimiter(out io.Writer) *LineLimiter {
	return NewLineLimiterN(out, 0)
}

func NewLineLimiterN(out io.Writer, limit int) *LineLimiter {
	if limit <= 0 {
		limit = lineLimit
	}
	return &LineLimiter{out: out, limit: limit}
}

func (l *LineLimiter) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			l.pending = append(l.pending, p...)
			return n, nil
		}
		line := append(l.pending, p[:i+1]...)
		l.pending = nil
		p = p[i+1:]
		if err := l.emit(line); err != nil {
			return n, err
		}
	}
	return n, nil
}

func (l *LineLimiter) emit(line []byte) error {
	limit := l.limit
	if limit <= 0 {
		limit = lineLimit
	}
	if l.shown < limit {
		l.shown++
		_, err := l.out.Write(line)
		return err
	}
	l.hidden++
	return nil
}
