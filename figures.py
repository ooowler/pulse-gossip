"""Два графика для README по сохранённым прогонам"""

import csv
from collections import defaultdict
from pathlib import Path
from statistics import mean, median

import matplotlib.pyplot as plt


RESULTS = Path(__file__).parent / "results"
LOSSES = [0, 1, 5, 10, 20, 30]


def samples(name):
    with (RESULTS / f"{name}.csv").open(encoding="utf-8") as data:
        for row in csv.DictReader(data):
            if row["nodes"] == "128" and row["failed"] == "13":
                yield row


def plot(name, series, ticks, ylabel, caption):
    fig, ax = plt.subplots(figsize=(10, 5), dpi=160)
    fig.subplots_adjust(left=.12, right=.78, bottom=.25, top=.94)
    ax.set_xticks(LOSSES)
    ax.set_xlim(0, 30)
    ax.set_yticks(ticks)
    ax.set_ylim(0, ticks[-1])
    ax.set_xlabel("Потери пакетов, %", fontsize=12, labelpad=9)
    ax.set_ylabel(ylabel, fontsize=12, labelpad=10)
    ax.spines[["top", "right"]].set_visible(False)
    ax.spines[["left", "bottom"]].set_color("#87959b")
    ax.tick_params(labelsize=11, colors="#394954", length=3, pad=6)
    ax.grid(axis="y", color="#dce4e7", linewidth=.7)

    for label, values, color, marker in series:
        ax.plot(LOSSES, values, color=color, marker=marker, markersize=6,
                linewidth=1.6, markeredgecolor="white", clip_on=False, zorder=3)
        ax.annotate(label, (30, values[-1]), xytext=(10, 0), textcoords="offset points",
                    va="center", color=color, size=12, weight="bold")

    fig.text(.5, .045, caption, ha="center", size=12, color="#394954")
    fig.savefig(RESULTS / f"{name}.png", facecolor="white")
    plt.close(fig)


def delivery():
    times = defaultdict(list)
    for row in samples("delivery"):
        if int(row["t95"]) >= 0:
            times[row["method"], int(row["loss"])].append(int(row["t95"]))

    series = []
    for key, label, color, marker in [
        ("push", "Push", "#bb4810", "s"),
        ("push-pull", "Push-Pull", "#3659b3", "^"),
        ("push-5", "Push × 5", "#007669", "o"),
    ]:
        series.append((label, [median(times[key, p]) for p in LOSSES], color, marker))

    plot("delivery", series, range(0, 1201, 200), "Медиана T95, мс",
         "Время доставки обновления до 95% исправных узлов")


def detection():
    counts = defaultdict(list)
    for row in samples("detection"):
        if row["blocked"] == "1" and row["suspect"] == "2" and row["remove"] == "5":
            counts[row["mode"], int(row["loss"])].append(int(row["false_removals"]))

    series = [
        ("Три повтора", [mean(counts["retry", p]) for p in LOSSES], "#bb4810", "s"),
        ("Три посредника", [mean(counts["indirect", p]) for p in LOSSES], "#007669", "o"),
    ]
    plot("detection", series, range(0, 17, 2), "Ложные исключения за 6 с",
         "Среднее число ошибок при обрыве прямой связи на одну секунду")


if __name__ == "__main__":
    delivery()
    detection()
