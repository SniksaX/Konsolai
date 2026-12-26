package llm

import "testing"

func TestCopyKeepsTheSettingsOfATurnToItself(t *testing.T) {
	c := New("http://127.0.0.1:1/v1", "")
	c.SetVision(true)
	c.SetMaxParallel(4)
	turn := c.Copy()
	if !turn.ReadsPictures() {
		t.Error("the copy lost a setting")
	}
	turn.SetMaxParallel(1)
	turn.SetVision(false)
	if !c.ReadsPictures() || c.maxParallel != 4 {
		t.Errorf("the turn changed the client: pictures %v, %d requests at the same time", c.ReadsPictures(), c.maxParallel)
	}
	turn.contextWindow, turn.windowReady, turn.model = 32768, true, "served"
	c.Learn(turn)
	if next := c.Copy(); next.contextWindow != 32768 || !next.windowReady || next.model != "served" {
		t.Errorf("the next copy has to ask again: %d, %q", next.contextWindow, next.model)
	}
	(*Client)(nil).Learn(turn)
	if (*Client)(nil).Copy() != nil {
		t.Error("nil gives nil")
	}
}
