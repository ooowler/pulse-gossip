package main

import (
	"fmt"
	"math/rand/v2"
	"slices"
)

type Detection struct {
	Events        [][3]int `json:"events"` // Время, узел, состояние (0 жив, 1 подозрение, 2 исключён)
	Bytes         int      `json:"bytes"`
	Packets       int      `json:"packets"`
	FalseSuspects int      `json:"falseSuspects"`
	FalseRemovals int      `json:"falseRemovals"`
	Delay         int      `json:"delay"`
	Missed        int      `json:"missed"`
}

type probeNetwork struct {
	loss    int
	down    []bool
	blocked bool
	packets int
	view    *terminal
}

func (net *probeNetwork) send(rng *rand.Rand, from, to int) string {
	net.packets++
	if rng.IntN(100) < net.loss {
		return "потеря в сети"
	}
	if net.down[to] {
		return "узел выключен"
	}

	// Нарушены только прямые связи наблюдателя с узлами 1…16
	if net.blocked && ((from == 0 && to <= 16) || (to == 0 && from <= 16)) {
		return "обрыв маршрута"
	}
	return ""
}

func (net *probeNetwork) ping(rng *rand.Rand, node, via, attempt int) bool {
	path := []int{0, node, 0}
	steps := []string{"PING", "ACK"}
	if via != 0 {
		path = []int{0, via, node, via, 0}
		steps = []string{"REQ", "PING", "ACK", "ACK"}
	}

	debug := net.view != nil && net.view.debug
	trace := "0"
	if debug && attempt > 0 {
		kind := "повтор"
		if via != 0 {
			kind = "косвенная"
		}
		trace = fmt.Sprintf("%s %d  0", kind, attempt)
	}

	for i, step := range steps {
		if debug {
			trace += fmt.Sprintf(" %s→%d", step, path[i+1])
		}
		if reason := net.send(rng, path[i], path[i+1]); reason != "" {
			if debug {
				net.view.log(node, "%s  %s", trace, reason)
			}
			return false
		}
	}
	if debug {
		net.view.log(node, "%s  ответ", trace)
	}
	return true
}

func (net *probeNetwork) recheck(rng *rand.Rand, node int, mode string) bool {
	// Три параллельных маршрута расходуют трафик даже при успехе первого
	answered := false
	var helpers [3]int
	for i := range helpers {
		if mode == "retry" {
			if net.ping(rng, node, 0, i+1) {
				answered = true
			}
			continue
		}

		// Наблюдатель не знает, кто из помощников уже отказал
		via := 1 + rng.IntN(len(net.down)-1)
		for via == node || slices.Contains(helpers[:i], via) {
			via = 1 + rng.IntN(len(net.down)-1)
		}
		helpers[i] = via
		if net.ping(rng, node, via, i+1) {
			answered = true
		}
	}
	return answered
}

func (d *Detection) confirm(misses []int, suspect, node, at int) {
	if misses[node] >= suspect {
		d.Events = append(d.Events, [3]int{at, node, 0})
	}
	misses[node] = 0
}

func detect(n, loss, failed int, seed int64, mode string, suspect, remove int, blocked bool, view *terminal) Detection {
	const crash = 2000
	d := Detection{Events: [][3]int{}, Delay: -1}
	net := probeNetwork{loss: loss, down: make([]bool, n), view: view}
	// Первичные пробы совпадают у всех режимов при одинаковом seed
	primary := rand.New(rand.NewPCG(uint64(seed), 41))
	extra := rand.New(rand.NewPCG(uint64(seed), 42))
	misses := make([]int, n)
	pending := make([]int, 0, n)
	delays := make([]int, 0, failed)
	replyTime := 40
	if mode == "indirect" {
		replyTime = 60
	}

	for t := 0; t < 6000; t += 100 {
		if t == crash {
			net.down = failedNodes(n, failed, seed)
		}
		net.blocked = blocked && t >= 3000 && t < 4000

		// Один переход занимает 10 мс, наблюдение продолжается и после исключения
		pending = pending[:0]
		for node := 1; node < n; node++ {
			if net.ping(primary, node, 0, 0) {
				d.confirm(misses, suspect, node, t+20)
			} else {
				pending = append(pending, node)
			}
		}

		if mode != "direct" {
			if view != nil && view.tty && view.debug && view.id == 0 && len(pending) > 0 {
				view.focus = pending[0]
			}
			unanswered := pending[:0]
			for _, node := range pending {
				if net.recheck(extra, node, mode) {
					d.confirm(misses, suspect, node, t+replyTime)
				} else {
					unanswered = append(unanswered, node)
				}
			}
			pending = unanswered
		}

		for _, node := range pending {
			misses[node]++
			switch misses[node] {
			case suspect:
				d.Events = append(d.Events, [3]int{t + 100, node, 1})
				if !net.down[node] {
					d.FalseSuspects++
				}
			case remove:
				d.Events = append(d.Events, [3]int{t + 100, node, 2})
				if net.down[node] {
					delays = append(delays, t+100-crash)
				} else {
					d.FalseRemovals++
				}
			}
		}

		if view != nil {
			view.probeRound(t+100, misses, net.down, net.blocked, d.FalseRemovals)
		}
	}

	// Задержки уже по порядку, ранее исключённые узлы не получают фиктивный ноль
	d.Missed = failed - len(delays)
	if count := len(delays); count > 0 {
		d.Delay = (delays[(count-1)/2] + delays[count/2]) / 2
	}
	d.Packets = net.packets
	d.Bytes = net.packets * 32
	return d
}
