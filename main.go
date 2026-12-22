package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
)

const repetitions = 100
const exampleSeed = 42

func failedNodes(n, failed int, seed int64) []bool {
	out := make([]bool, n)
	random := rand.New(rand.NewPCG(uint64(seed), 789))
	for _, id := range random.Perm(n - 1)[:failed] {
		out[id+1] = true
	}

	return out
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

// Порог считается от всех исправных получателей, включая тех, кто не получил версию
func threshold(times []int, total, percent int) int {
	rank := (total*percent + 99) / 100
	if rank > len(times) {
		return -1
	}

	return times[rank-1]
}

func deliveries(output *bufio.Writer, examples map[string]any, n, loss, failed int) {
	total := n - 1 - failed
	times := make([]int, 0, total)
	for _, method := range []string{"unicast", "multicast", "broadcast", "push", "pull", "push-pull", "push-3", "push-5"} {
		for seed := int64(1); seed <= repetitions; seed++ {
			d := deliver(n, loss, failed, seed, method, nil)
			times = times[:0]
			for _, t := range d.Times[1:] {
				if t >= 0 {
					times = append(times, t)
				}
			}
			slices.Sort(times)

			fmt.Fprintf(output, "%d,%d,%d,%d,%s,%d,%d,%d,%.8f,%d,%d\n",
				n, loss, failed, seed, method, threshold(times, total, 50),
				threshold(times, total, 95), threshold(times, total, 100),
				float64(len(times))/float64(total), d.Bytes, d.Packets)

			if n == 128 && seed == exampleSeed {
				examples[fmt.Sprintf("%d/%d/%s", loss, failed, method)] = d
			}
		}
	}
}

func detections(output *bufio.Writer, examples map[string]any, loss, failed int) {
	examples[fmt.Sprintf("failed/%d", failed)] = failedNodes(128, failed, exampleSeed)
	for _, mode := range []string{"direct", "retry", "indirect"} {
		for blocked := 0; blocked <= 1; blocked++ {
			for _, pair := range [][2]int{{1, 3}, {2, 5}, {3, 7}, {2, 3}, {2, 7}, {1, 5}, {3, 5}} {
				for seed := int64(1); seed <= repetitions; seed++ {
					d := detect(128, loss, failed, seed, mode, pair[0], pair[1], blocked == 1, nil)
					fmt.Fprintf(output, "128,%d,%d,%d,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d\n",
						loss, failed, seed, mode, blocked, pair[0], pair[1],
						d.FalseSuspects, d.FalseRemovals, d.Delay, d.Missed, d.Bytes, d.Packets)

					if seed == exampleSeed {
						examples[fmt.Sprintf("%d/%d/%s/%d/%d/%d", loss, failed, mode, blocked, pair[0], pair[1])] = d
					}
				}
			}
		}
	}
}

func main() {
	if len(os.Args) != 2 || os.Args[1] != "batch" {
		demo(os.Args[1:])
		return
	}

	check(os.MkdirAll("results", 0755))
	deliveryFile, err := os.Create("results/delivery.csv")
	check(err)
	detectionFile, err := os.Create("results/detection.csv")
	check(err)
	a, b := bufio.NewWriter(deliveryFile), bufio.NewWriter(detectionFile)
	fmt.Fprintln(a, "nodes,loss,failed,seed,method,t50,t95,t100,coverage,bytes,packets")
	fmt.Fprintln(b, "nodes,loss,failed,seed,mode,blocked,suspect,remove,false_suspects,false_removals,delay,missed,bytes,packets")

	examples := make(map[string]any)
	for _, n := range []int{128, 256, 512} {
		for _, loss := range []int{0, 1, 5, 10, 20, 30} {
			for _, percent := range []int{0, 5, 10, 20} {
				failed := ((n-1)*percent + 50) / 100
				deliveries(a, examples, n, loss, failed)
				if n == 128 {
					detections(b, examples, loss, failed)
				}
			}
			fmt.Printf("%d узлов, потери %d%%\n", n, loss)
		}
	}

	check(a.Flush())
	check(b.Flush())
	check(deliveryFile.Close())
	check(detectionFile.Close())

	if _, err := os.Stat("web"); os.IsNotExist(err) {
		return
	}
	data, err := json.Marshal(examples)
	check(err)
	check(os.WriteFile("web/runs.js", append([]byte("const runs = "), data...), 0644))
}
