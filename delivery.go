package main

import (
	"math"
	"math/rand/v2"
	"slices"
)

const (
	deliveryWindow = 2000
	exchangePeriod = 80
	toSwitch       = 2
	pathDelay      = toSwitch + 3
	dataBytes      = 256
	requestBytes   = 32
)

type Delivery struct {
	Times   []int `json:"times"`
	Parents []int `json:"parents"`
	Bytes   int   `json:"bytes"`
	Packets int   `json:"packets"`
}

type deliveryNet struct {
	Delivery
	peers *rand.Rand
	links *rand.Rand
	drop  float64
	free  []int
	view  *terminal
}

func deliver(n, loss, failed int, seed int64, method string, view *terminal) Delivery {
	net := deliveryNet{
		Delivery: Delivery{Times: make([]int, n), Parents: make([]int, n)},
		peers:    rand.New(rand.NewPCG(uint64(seed), 1)),
		links:    rand.New(rand.NewPCG(uint64(seed), 2)),
		drop:     1 - math.Sqrt(1-float64(loss)/100),
		free:     make([]int, n),
		view:     view,
	}

	for id, down := range failedNodes(n, failed, seed) {
		net.Parents[id] = -1
		net.Times[id] = -1
		if down {
			net.Times[id] = -2
		}
	}
	net.Times[0] = 0

	switch method {
	case "unicast", "multicast", "broadcast":
		net.direct(method)
	case "push", "pull", "push-pull", "push-3", "push-5":
		fanout := map[string]int{"push": 1, "push-pull": 1, "push-3": 3, "push-5": 5}
		for t := 0; t < deliveryWindow; t += exchangePeriod {
			if method != "pull" {
				net.push(t, min(fanout[method], n-1))
			}
			if method == "pull" || method == "push-pull" {
				net.pull(t)
			}
			if view != nil && view.deliveryRound(t+exchangePeriod, net.Times) {
				break
			}
		}
	default:
		panic("Неизвестный метод рассылки " + method)
	}
	return net.Delivery
}

func (net *deliveryNet) link(size int) bool {
	net.Packets++
	net.Bytes += size
	return net.links.Float64() >= net.drop
}

// Один исходящий пакет в миллисекунду, включая запросы и ответы
func (net *deliveryNet) uplink(from, ready, size int) (int, string) {
	t := max(ready, net.free[from])
	net.free[from] = t + 1
	if t < deliveryWindow && !net.link(size) {
		return t, "потеря до коммутатора"
	}
	if t+toSwitch >= deliveryWindow {
		return t, "конец окна"
	}
	return t, ""
}

// До коммутатора потеря общая для всей группы, после него независимая для каждой копии
func (net *deliveryNet) data(from, first, end, ready int) {
	t, reason := net.uplink(from, ready, dataBytes)
	debug := net.view != nil && net.view.debug
	if reason != "" {
		if debug && t < deliveryWindow {
			net.view.group(from, first, end, reason)
		}
		return
	}

	arrival := t + pathDelay
	for to := first; to < end; to++ {
		if to == from {
			continue
		}

		seen := net.Times[to]
		switch {
		case !net.link(dataBytes):
			reason = "потеря после коммутатора"
		case arrival > deliveryWindow:
			reason = "конец окна"
		case seen == -2:
			reason = "узел выключен"
		case seen == -1 || seen > arrival:
			net.Times[to] = arrival
			net.Parents[to] = from
			reason = ""
		default:
			reason = "повторная копия"
		}
		if debug && reason == "" {
			net.view.log(to, "%03d → %03d  отправка %d мс  ·  прибытие %d мс", from, to, t, arrival)
		} else if debug {
			net.view.log(to, "%03d → %03d  отправка %d мс  ·  %s", from, to, t, reason)
		}
	}
}

func (net *deliveryNet) direct(method string) {
	n := len(net.Times)
	type group struct{ first, end int }
	var groups []group
	switch method {
	case "unicast":
		for _, id := range net.peers.Perm(n - 1) {
			groups = append(groups, group{id + 1, id + 2})
		}
	case "multicast":
		for i := range 8 {
			groups = append(groups, group{i * n / 8, (i + 1) * n / 8})
		}
	case "broadcast":
		groups = []group{{1, n}}
	}

	period := max(exchangePeriod, len(groups))
	for t := 0; t < deliveryWindow; t += period {
		for _, g := range groups {
			net.data(0, g.first, g.end, t)
		}
		if net.view != nil && net.view.deliveryRound(min(t+period, deliveryWindow), net.Times) {
			break
		}
	}
}

// В раунде участвуют только те отправители, у которых к его началу уже была версия
func (net *deliveryNet) push(t, fanout int) {
	var chosen [5]int
	for from, seen := range net.Times {
		if seen < 0 || seen > t {
			continue
		}

		for i := range fanout {
			to := net.peers.IntN(len(net.Times))
			for to == from || slices.Contains(chosen[:i], to) {
				to = net.peers.IntN(len(net.Times))
			}
			chosen[i] = to
			net.data(from, to, to+1, t)
		}
	}
}

func (net *deliveryNet) pull(t int) {
	for from, seen := range net.Times {
		if seen == -2 || (seen >= 0 && seen <= t) {
			continue
		}

		to := net.peers.IntN(len(net.Times) - 1)
		if to >= from {
			to++
		}

		sent, reason := net.uplink(from, t, requestBytes)
		if reason == "" {
			switch {
			case !net.link(requestBytes):
				reason = "потеря после коммутатора"
			case net.Times[to] == -2:
				reason = "узел выключен"
			case net.Times[to] < 0 || net.Times[to] > t:
				reason = "у соседа нет версии"
			}
		}
		if net.view != nil && net.view.debug {
			message := reason
			if message == "" {
				message = "сосед отправляет версию"
			}
			net.view.log(from, "%03d → %03d  запрос  %s", from, to, message)
		}
		if reason == "" {
			net.data(to, from, from+1, sent+pathDelay)
		}
	}
}
