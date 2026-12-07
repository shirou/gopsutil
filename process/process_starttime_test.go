package process

import "testing"

func TestIsSameProcessPrefersStartTime(t *testing.T) {
	p := &Process{startTime: 42}
	p2 := &Process{startTime: 42}

	if !p.isSameProcess(p2, 100, 200) {
		t.Fatal("expected the stable start time to identify the process")
	}

	p2.startTime = 43
	if p.isSameProcess(p2, 100, 100) {
		t.Fatal("expected a different start time to identify another process")
	}
}

func TestIsSameProcessFallsBackToCreateTime(t *testing.T) {
	p := &Process{}
	p2 := &Process{}

	if !p.isSameProcess(p2, 100, 100) {
		t.Fatal("expected matching create times to identify the process")
	}
	if p.isSameProcess(p2, 100, 200) {
		t.Fatal("expected different create times to identify another process")
	}
}
