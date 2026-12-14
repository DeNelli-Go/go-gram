package ext

import (
	"context"
	"testing"

	gogram "denelli.in/gogram/gogram"
)

func TestMultiRegistersBots(t *testing.T) {
	m := NewMulti()
	m.Add("first", gogram.NewClient(gogram.Config{}), NewDispatcher())
	m.Add("second", gogram.NewClient(gogram.Config{}), NewDispatcher())
	bots := m.Bots()
	if len(bots) != 2 || bots[0].Name != "first" || bots[1].Name != "second" {
		t.Fatalf("%+v", bots)
	}
}

func TestMultiNeedsABot(t *testing.T) {
	if err := NewMulti().Run(context.Background()); err == nil {
		t.Fatal("running with no bots should fail")
	}
}
