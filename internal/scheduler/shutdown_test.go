package scheduler

import (
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func TestShutdownContextCancelsOnTerminate(t *testing.T) {
	app := newSchedApp(t)
	ctx := shutdownContext(app)
	if ctx.Err() != nil {
		t.Fatal("shutdown context canceled before terminate")
	}
	if err := app.OnTerminate().Trigger(&core.TerminateEvent{App: app}, func(e *core.TerminateEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil {
		t.Fatal("shutdown context still live after terminate")
	}

	cleared := shutdownContext(app)
	if err := app.ResetBootstrapState(); err != nil {
		t.Fatal(err)
	}
	if cleared.Err() == nil {
		t.Fatal("shutdown context still live after bootstrap clear")
	}
}
