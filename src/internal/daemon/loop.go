package daemon

import (
	"context"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"sync"
	"time"
)

type StartLoopPayload struct {
	FileManager FileManagerInterface
	Interval    time.Duration
	State       *State
	JobQueue    *JobQueue
	Backend     torrents.TorrentBackend
	Librarian   files.Librarian
}

type LoopControl struct {
	UpdateInterval func(time.Duration)
	Cancel         context.CancelFunc
	Done           <-chan struct{}
}

type StartLoopFuncType func(StartLoopPayload) *LoopControl

func createStartFunc(p StartLoopPayload) func(d time.Duration, c context.Context) chan struct{} {
	return func(d time.Duration, c context.Context) chan struct{} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			select {
			case <-c.Done():
				logger.Logger.Info().Msg("Verification loop cancelled before start")
				return
			default:
			}
			p.State.SetStatus(StatusRunning)

			// The daily sweep and the search queue run beside the checks and stop with the loop
			// (decisions/190, decisions/191).
			go runSweepScheduler(c, p.FileManager)
			go runSearchQueueWorker(c, p)
			// The books worker's own budget (book_search_budget); idle while it is 0 (decisions/232).
			go runBookSearchWorker(c, p)

			for {
				select {
				case <-c.Done():
					logger.Logger.Info().Msg("Verification loop stopped")
					p.State.SetStatus(StatusStopped)
					return
				default:
				}

				p.State.SetStatus(StatusChecking)

				AnimeVerification(c, p.FileManager, p.State, p.JobQueue, p.Backend, p.Librarian)
				// Right after, with its own error: a book problem never fails the anime check.
				BookVerification(c, p.FileManager, p.Backend)

				select {
				case <-c.Done():
					logger.Logger.Info().Msg("Verification loop stopped")
					p.State.SetStatus(StatusStopped)
					return
				default:
					p.State.SetStatus(StatusRunning)
				}

				select {
				case <-time.After(d):
					continue
				case <-checkKick:
					// A sweep just stored new uploads: match them now.
					continue
				case <-c.Done():
					logger.Logger.Info().Msg("Verification loop stopped")
					p.State.SetStatus(StatusStopped)
					return
				}
			}
		}()
		return done
	}
}

func StartLoop(p StartLoopPayload) *LoopControl {
	var mu sync.Mutex
	ctx, cancel := context.WithCancel(context.Background())

	cancelPtr := &cancel

	start := createStartFunc(p)

	doneCh := start(p.Interval, ctx)
	donePtr := &doneCh

	return &LoopControl{
		UpdateInterval: func(newDur time.Duration) {
			mu.Lock()
			defer mu.Unlock()
			(*cancelPtr)()
			ctx, cancel = context.WithCancel(context.Background())
			cancelPtr = &cancel
			newDone := start(newDur, ctx)
			donePtr = &newDone
		},
		Cancel: func() {
			mu.Lock()
			defer mu.Unlock()
			(*cancelPtr)()
		},
		Done: func() <-chan struct{} {
			mu.Lock()
			defer mu.Unlock()
			return *donePtr
		}(),
	}
}
