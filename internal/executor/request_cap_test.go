package executor

import "testing"

func TestRequestCapCannotRaiseConfiguredLimit(t *testing.T) {
	e := &Executor{opts: Options{MaxAttempts: 3}}
	for _, tc := range []struct{ limit, want int }{{0, 3}, {1, 1}, {2, 2}, {8, 3}} {
		if got := e.newRouteLoop(Request{AttemptLimit: tc.limit}).attempts; got != tc.want {
			t.Fatal(tc, got)
		}
	}
	if e.newRouteLoop(Request{AttemptLimit: 3, OnlyAccount: "fixed"}).attempts != 1 {
		t.Fatal("pin widened")
	}
}
