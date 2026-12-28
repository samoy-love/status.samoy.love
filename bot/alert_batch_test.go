package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestAlertBatches(t *testing.T) {
	var events []Event
	for i := range 15 {
		events = append(events, Event{Kind: KindDown, Title: fmt.Sprintf("Сайт <%02d>", i), Project: fmt.Sprint(i % 2)})
	}
	upEvent := Event{Kind: KindUp, Project: "one", Title: "API"}
	events = append(events, upEvent, Event{Kind: KindRelease}, Event{Kind: KindRelease})
	batches := alertBatches(events)
	if len(batches) != 4 || len(batches[0]) != 15 {
		t.Fatal(batches)
	}
	text, project := batchMessage(batches[0])
	if project != "" {
		t.Fatal(project)
	}
	for _, e := range events[:15] {
		if strings.Count(text, formatEvent(e)) != 1 {
			t.Fatal(text)
		}
	}
	if msg, id := batchMessage(batches[1]); msg != formatEvent(upEvent) || id != "one" {
		t.Fatal(msg, id)
	}
	if _, id := batchMessage([]Event{upEvent, upEvent}); id != "one" {
		t.Fatal(id)
	}
	if len(alertBatches(nil)) != 0 {
		t.Fatal("empty batch")
	}
}
