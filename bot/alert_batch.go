package main

import (
	"fmt"
	"strings"
)

// В одном снимке агента сетевой сбой может затронуть все проверки.
// Не ждём следующего снимка и не объединяем разные виды событий.
func alertBatches(events []Event) [][]Event {
	var batches [][]Event
	positions := map[Kind]int{}
	for _, e := range events {
		switch e.Kind {
		case KindDown, KindUp, KindStillDown:
			if i, ok := positions[e.Kind]; ok {
				batches[i] = append(batches[i], e)
				continue
			}
			positions[e.Kind] = len(batches)
		}
		batches = append(batches, []Event{e})
	}
	return batches
}

func batchMessage(events []Event) (string, string) {
	first := events[0]
	if len(events) == 1 {
		return formatEvent(first), first.Project
	}
	project := first.Project
	var lines []string
	for _, e := range events {
		if e.Project != project {
			project = ""
		}
		lines = append(lines, formatEvent(e))
	}
	return fmt.Sprintf("<b>Проверок в одном обходе — %d</b>\n\n%s", len(events), strings.Join(lines, "\n\n")), project
}
