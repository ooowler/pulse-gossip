package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

const machines = 128

type attempt struct {
	target int
	text   string
}

type terminal struct {
	method string
	loss   int
	failed int
	seed   int64
	debug  bool
	id     int
	delay  time.Duration
	input  *bufio.Scanner
	tty    bool
	round  int
	focus  int
	lines  []attempt
}

func demo(args []string) {
	var view terminal
	flags := flag.NewFlagSet("pulse", flag.ExitOnError)
	flags.StringVar(&view.method, "method", "push", "unicast, multicast, broadcast, push, pull, push-pull, push-3, push-5, direct, retry, indirect")
	flags.IntVar(&view.loss, "loss", 20, "потеря пакетов в процентах (0–100)")
	flags.IntVar(&view.failed, "failed", 13, "сколько машин отключить (0–126)")
	flags.Int64Var(&view.seed, "seed", exampleSeed, "начальное значение генератора")
	flags.BoolVar(&view.debug, "debug", false, "показать попытки и причины сбоев")
	flags.IntVar(&view.id, "id", 0, "показать попытки для одной цели (1–127)")
	flags.DurationVar(&view.delay, "delay", 400*time.Millisecond, "пауза между кадрами")
	step := flags.Bool("step", false, "следующий раунд по Enter")
	blocked := flags.Bool("blocked", true, "при опросе прервать связь с 1–16 с 3 до 4 с")
	if len(args) > 0 && args[0] == "demo" {
		args = args[1:]
	}
	flags.Parse(args)
	if flags.NArg() != 0 || view.loss < 0 || view.loss > 100 || view.failed < 0 || view.failed >= machines-1 ||
		view.id < 0 || view.id >= machines || view.delay < 0 {
		flags.Usage()
		os.Exit(2)
	}

	output, err := os.Stdout.Stat()
	check(err)
	view.tty = output.Mode()&os.ModeCharDevice != 0
	view.debug = view.debug || view.id != 0
	if *step {
		view.input = bufio.NewScanner(os.Stdin)
	}

	switch view.method {
	case "direct", "retry", "indirect":
		detect(machines, view.loss, view.failed, view.seed, view.method, 2, 5, *blocked, &view)
	case "unicast", "multicast", "broadcast", "push", "pull", "push-pull", "push-3", "push-5":
		deliver(machines, view.loss, view.failed, view.seed, view.method, &view)
	default:
		fmt.Fprintln(os.Stderr, "Неизвестный метод", view.method)
		flags.Usage()
		os.Exit(2)
	}
}

func (v *terminal) log(target int, format string, args ...any) {
	if v.id == 0 || v.id == target {
		v.lines = append(v.lines, attempt{target, fmt.Sprintf(format, args...)})
	}
}

// До размножения теряется один пакет на всю группу
func (v *terminal) group(from, first, end int, reason string) {
	if end-first == 1 {
		v.log(first, "%03d → %03d  данные  %s", from, first, reason)
	} else if v.id == 0 || (v.id >= first && v.id < end) {
		v.log(v.id, "%03d → %03d…%03d  данные  %s", from, max(1, first), end-1, reason)
	}
}

func (v *terminal) deliveryRound(at int, times []int) bool {
	var received [machines]bool
	count, last := 0, 0
	for id, t := range times {
		if id != 0 && t >= 0 && t <= at {
			received[id] = true
			count++
			last = max(last, t)
		}
	}

	total := machines - 1 - v.failed
	status := fmt.Sprintf("Получили %d из %d  ·  Осталось %d  ·  Выключено %d", count, total, total-count, v.failed)
	if count == total {
		status += fmt.Sprintf("  ·  T100 %d мс", last)
	}
	done := count == total || at == deliveryWindow
	v.draw(at, received, "● источник   ✓ получил   ✗ без сообщения", status, done)
	return done
}

func (v *terminal) probeRound(at int, misses []int, down []bool, blocked bool, falseRemovals int) {
	var replied [machines]bool
	answers, offline, excluded := 0, 0, 0
	for id := 1; id < machines; id++ {
		if misses[id] == 0 {
			replied[id] = true
			answers++
		}
		if down[id] {
			offline++
		}
		if misses[id] >= 5 {
			excluded++
		}
	}

	status := fmt.Sprintf("Ответили %d  ·  Без ответа %d  ·  Исключено %d", answers, machines-1-answers, excluded)
	if v.debug {
		status += fmt.Sprintf("\nМодель  ·  Выключено %d  ·  Ложных исключений всего %d", offline, falseRemovals)
		if blocked {
			status += "  ·  Обрыв 1–16"
		}
	}
	v.draw(at, replied, "● наблюдатель   ✓ ответил   ✗ нет ответа в этом раунде", status, at == 6000)
}

func (v *terminal) draw(at int, ok [machines]bool, legend, status string, done bool) {
	v.round++
	var out strings.Builder
	if v.tty {
		out.WriteString("\033[H\033[J")
	}
	fmt.Fprintf(&out, "%s  ·  Раунд %02d  ·  %d мс", v.method, v.round, at)
	if v.debug {
		fmt.Fprintf(&out, "  ·  Потери %d%%  ·  seed %d", v.loss, v.seed)
	}
	fmt.Fprintln(&out)
	fmt.Fprintln(&out, status)

	if v.tty || done || v.input != nil {
		fmt.Fprintf(&out, "\n%s\n", legend)
		for id, success := range ok {
			mark, color := "✗", "31"
			if id == 0 {
				mark, color = "●", "36"
			} else if success {
				mark, color = "✓", "32"
			}
			if v.tty {
				fmt.Fprintf(&out, "\033[%sm%s%03d\033[0m", color, mark, id)
			} else {
				fmt.Fprintf(&out, "%s%03d", mark, id)
			}
			if id%16 == 15 {
				out.WriteByte('\n')
			} else {
				out.WriteByte(' ')
			}
		}
	}

	if v.debug {
		fmt.Fprintf(&out, "\nПопытки за раунд  ·  всего %d", len(v.lines))
		if v.id != 0 || v.focus != 0 {
			fmt.Fprintf(&out, "  ·  цель %03d", max(v.id, v.focus))
		} else if v.tty && len(v.lines) > 5 {
			fmt.Fprint(&out, "  ·  первые 5")
		}
		fmt.Fprintln(&out)
		shown := 0
		for _, line := range v.lines {
			if v.focus != 0 && line.target != v.focus {
				continue
			}
			fmt.Fprintln(&out, line.text)
			shown++
			if v.tty && shown == 5 {
				break
			}
		}
		v.lines = v.lines[:0]
		v.focus = 0
	}
	fmt.Print(out.String())
	if done {
		return
	}
	if v.input != nil {
		fmt.Print("Enter  дальше     q  выход  ")
		if !v.input.Scan() || v.input.Text() == "q" {
			os.Exit(0)
		}
	} else if v.tty {
		<-time.After(v.delay)
	}
}
