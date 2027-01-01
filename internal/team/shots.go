package team

import (
	"slices"
	"sync"

	"github.com/SniksaX/Konsolai/internal/look"
)

// A run that paused or is over keeps the newest pictures of its pages, so that the user still
// sees the page while it waits, after "Go on" and at the end. They are in memory alone and never stored.

// pausedShots is how many of these runs keep their pictures.
const pausedShots = 6

var paused struct {
	sync.Mutex
	runs []pausedRun
}

type pausedRun struct {
	dir   string
	shots map[string][][]pageShot
}

// keepShots puts the newest look of each worker away. The caller holds t.mu.
func (t *Team) keepShots() {
	last := map[string][][]pageShot{}
	for worker, looks := range t.shots {
		if n := len(looks); n > 0 {
			last[worker] = looks[n-1:]
		}
	}
	takeShots(t.o.Dir)
	if len(last) == 0 {
		return
	}
	paused.Lock()
	defer paused.Unlock()
	paused.runs = append(paused.runs, pausedRun{t.o.Dir, last})
	paused.runs = paused.runs[max(0, len(paused.runs)-pausedShots):]
}

// takeShots gives the pictures of a run back to it, and keeps them no longer.
func takeShots(dir string) map[string][][]pageShot {
	paused.Lock()
	defer paused.Unlock()
	i := slices.IndexFunc(paused.runs, func(r pausedRun) bool { return r.dir == dir })
	if i < 0 {
		return nil
	}
	shots := paused.runs[i].shots
	paused.runs = slices.Delete(paused.runs, i, i+1)
	return shots
}

// PausedPicture is PagePicture of a run that paused or is over.
func PausedPicture(dir, hash string) (picture []byte, parts []look.Part) {
	paused.Lock()
	defer paused.Unlock()
	for _, r := range paused.runs {
		if r.dir == dir {
			return pictureIn(r.shots, hash)
		}
	}
	return nil, nil
}

func pictureIn(shots map[string][][]pageShot, hash string) ([]byte, []look.Part) {
	for _, looks := range shots {
		for _, one := range looks {
			for _, s := range one {
				if s.hash == hash {
					return s.picture, s.parts
				}
			}
		}
	}
	return nil, nil
}
