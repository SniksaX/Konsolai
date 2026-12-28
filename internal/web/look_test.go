package web

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/pictures"
)

// TestLookPictures: the page gets the pictures of a look by a route, only while
// the question is open. No frame has their bytes.
func TestLookPictures(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 39, 90))); err != nil {
		t.Fatal(err)
	}
	picture := b.Bytes()
	info, err := pictures.Check("phone.png", picture)
	if err != nil {
		t.Fatal(err)
	}
	q := interaction.ReviewQuestion("keep?", "", "", []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceReject})
	q.Review = &interaction.Review{Look: &interaction.ReviewLook{Page: "/", Views: []interaction.ReviewView{
		{Name: "phone", Width: 390, Hash: info.Hash, PictureWidth: 39, PictureHeight: 90, Picture: picture},
		{Name: "desktop", Width: 1280},
	}}}

	s := &Server{}
	lt, _ := s.newTurn(context.Background(), "s", "", TurnRequest{})
	s.registerTurnLocked(lt)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = (&webTransport{turn: lt}).Ask(context.Background(), q)
	}()
	var id string
	for i := 0; i < 1000 && id == ""; i++ {
		time.Sleep(time.Millisecond)
		lt.mu.Lock()
		for id = range lt.pending {
		}
		lt.mu.Unlock()
	}

	mux := http.NewServeMux()
	for _, add := range extraRoutes {
		add(s, mux)
	}
	get := func(method, question, hash string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/api/questions/"+question+"/pictures/"+hash, nil))
		return w
	}

	w := get("GET", id, info.Hash)
	h := w.Header()
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), picture) {
		t.Fatalf("the picture: %d, %d bytes", w.Code, w.Body.Len())
	}
	if h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "no-store" {
		t.Errorf("headers %v", h)
	}
	for _, other := range [][2]string{{"q1", info.Hash}, {id, "ab"}, {id, "%20"}} {
		if w := get("GET", other[0], other[1]); w.Code != 404 {
			t.Errorf("%v: %d", other, w.Code)
		}
	}
	if w := get("POST", id, info.Hash); w.Code != 405 {
		t.Errorf("POST: %d", w.Code)
	}

	data, _ := json.Marshal(frameData(t, lt, "question"))
	if !strings.Contains(string(data), info.Hash) || len(data) > 2000 || strings.Contains(string(data), `"Picture"`) {
		t.Errorf("the frame: %s", data)
	}

	if code, msg := lt.answer(id, interaction.Answer{Choice: interaction.ChoiceReject}); code != 204 {
		t.Fatal(msg)
	}
	<-done
	if w := get("GET", id, info.Hash); w.Code != 404 {
		t.Errorf("after the answer: %d", w.Code)
	}
}
