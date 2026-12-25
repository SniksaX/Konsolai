package vt

import "testing"

func TestScreen(t *testing.T) {
	s := New(10, 3)
	_, _ = s.Write([]byte("one\ntwo\r\n0123456789\nabc"))
	if got := s.All(); got != "one\ntwo\n0123456789\nabc" {
		t.Errorf("%q", got)
	}
	s = New(10, 3)
	_, _ = s.Write([]byte("one\r\ntwo\r\n0123456789ab\r\x1b[1A\x1b[2Kx"))
	if got := s.All(); got != "one\ntwo\nx\nab" || s.Scrolled() != 1 {
		t.Errorf("%q %d", got, s.Scrolled())
	}
	s = New(10, 4)
	_, _ = s.Write([]byte("0123456789\r\nabc\x1b[1mZ"))
	s.Resize(6, 4)
	if r, c := s.Cursor(); s.All() != "012345\n6789\nabcZ" || r != 2 || c != 4 {
		t.Errorf("%q %d %d", s.All(), r, c)
	}
	s.Resize(12, 4)
	if s.All() != "0123456789\nabcZ" {
		t.Errorf("%q", s.All())
	}
	if s.ANSI() != "0123456789\nabc\x1b[0m\x1b[1mZ\x1b[0m\n" {
		t.Errorf("%q", s.ANSI())
	}
}

func TestLastColumnIsPending(t *testing.T) {
	s := New(4, 3)
	_, _ = s.Write([]byte("abcd\x1b[K\r\nxy"))
	if got := s.All(); got != "abc\nxy" {
		t.Errorf("%q", got)
	}
	s = New(4, 3)
	_, _ = s.Write([]byte("abcdefg\r\nxy"))
	s.Resize(8, 3)
	if r, c := s.Cursor(); s.All() != "abcdefg\nxy" || r != 1 || c != 2 {
		t.Errorf("%q at %d %d", s.All(), r, c)
	}
}
