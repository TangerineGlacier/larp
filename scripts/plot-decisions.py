#!/usr/bin/env python3
"""Plot the decision layer's probabilities per hook over turns.

Reads the JSON lines that `larp replay` (or `larp decisions`) writes and draws, for each decision
hook, the probability its decisions rested on at every turn of the session. Shadow decisions
(the hook decided and did not act) are hollow markers, decisions it acted on are filled, and a
decision whose backend failed is a red cross at zero.

    larp replay session.jsonl --policy hooks.json > decisions.jsonl
    python3 scripts/plot-decisions.py decisions.jsonl                 # decisions.png, if matplotlib is installed
    python3 scripts/plot-decisions.py decisions.jsonl --ascii         # a text chart, no dependencies
    python3 scripts/plot-decisions.py decisions.jsonl --question risk # one question's probability

The x axis counts turns across the whole replay: each (run, turn) pair is one position, in the
order it first appears. Python 3.8+; matplotlib is optional.
"""

import argparse
import json
import sys

SPARK = "▁▂▃▄▅▆▇█"


def read(paths):
    """Yield (source, line number, decoded record) for every line of every input."""
    for path in paths:
        stream = sys.stdin if path == "-" else open(path, encoding="utf-8")
        with stream:
            for n, line in enumerate(stream, 1):
                line = line.strip()
                if not line:
                    continue
                try:
                    yield path, n, json.loads(line)
                except json.JSONDecodeError as err:
                    sys.exit(f"{path}:{n}: not JSON: {err}")


def answer_probability(answer, question_type=None):
    """The probability an answer stands for: the chosen option's, max(p, 1-p) for a bool, a score's confidence."""
    kind = answer.get("type")
    if kind == "choice":
        return answer.get("probabilities", {}).get(answer.get("choice"), 0.0)
    if kind == "bool":
        p = answer.get("probability", 0.0)
        return max(p, 1.0 - p)
    return answer.get("confidence", 0.0)


def probability(record, question=None):
    """The decision's probability: the record's own, else the question's, else the top answer's."""
    answers = (record.get("classification") or {}).get("answers") or {}
    if question is not None:
        return answer_probability(answers[question]) if question in answers else None
    if record.get("probability"):
        return record["probability"]
    if not answers:
        return None
    return max(answer_probability(a) for a in answers.values())


def collect(paths, question):
    """Return {hook: [point]} with each point {x, p, acted, error, action}; also the number of turns."""
    positions = {}
    hooks = {}
    for _, _, rec in read(paths):
        subject = rec.get("subject") or {}
        key = (subject.get("runId", ""), subject.get("turn", 0))
        if key not in positions:
            positions[key] = len(positions) + 1
        p = probability(rec, question)
        error = bool(rec.get("error"))
        if p is None and not error:
            continue
        hooks.setdefault(rec.get("hook", "?"), []).append({
            "x": positions[key],
            "p": 0.0 if p is None else p,
            "acted": bool(rec.get("acted")),
            "error": error,
            "action": rec.get("action", ""),
        })
    return hooks, len(positions)


def ascii_chart(hooks, turns, out):
    if not hooks:
        print("no decisions to plot", file=out)
        return
    width = max(turns, 1)
    for hook in sorted(hooks):
        points = hooks[hook]
        cells = [" "] * width
        for pt in points:
            level = min(int(pt["p"] * len(SPARK)), len(SPARK) - 1)
            cells[pt["x"] - 1] = "x" if pt["error"] else SPARK[level]
        values = [pt["p"] for pt in points if not pt["error"]]
        stats = (f"n={len(points)} mean={sum(values) / len(values):.2f} min={min(values):.2f} max={max(values):.2f}"
                 if values else f"n={len(points)} (all failed)")
        acted = sum(1 for pt in points if pt["acted"])
        errors = sum(1 for pt in points if pt["error"])
        extra = f" acted={acted}" if acted else ""
        extra += f" errors={errors}" if errors else ""
        print(f"{hook:<11} |{''.join(cells)}|  {stats}{extra}", file=out)
    print(f"{'':<11}  turn 1{' ' * max(width - 7 - len(str(width)), 1)}{width}   (▁ p=0 … █ p=1, x = backend failed)", file=out)


def draw(hooks, turns, path):
    import matplotlib

    matplotlib.use("Agg")
    import matplotlib.pyplot as plt
    from matplotlib.ticker import MaxNLocator

    names = sorted(hooks)
    fig, axes = plt.subplots(len(names), 1, sharex=True, squeeze=False, figsize=(10, 2.2 * len(names) + 0.8))
    for ax, hook in zip(axes[:, 0], names):
        points = hooks[hook]
        ok = [pt for pt in points if not pt["error"]]
        ax.plot([pt["x"] for pt in ok], [pt["p"] for pt in ok], color="#9aa0aa", linewidth=0.8, zorder=1)
        for acted, face in ((False, "none"), (True, "#3b6fe0")):
            sel = [pt for pt in ok if pt["acted"] == acted]
            ax.scatter([pt["x"] for pt in sel], [pt["p"] for pt in sel], s=28, facecolors=face,
                       edgecolors="#3b6fe0", zorder=2, label="acted" if acted else "shadow")
        failed = [pt for pt in points if pt["error"]]
        if failed:
            ax.scatter([pt["x"] for pt in failed], [0] * len(failed), marker="x", color="#d33", zorder=3, label="backend failed")
        ax.set_ylim(-0.05, 1.05)
        ax.set_ylabel(hook)
        ax.xaxis.set_major_locator(MaxNLocator(integer=True))
        ax.grid(alpha=0.25)
    handles = {}
    for ax in axes[:, 0]:
        for handle, label in zip(*ax.get_legend_handles_labels()):
            handles.setdefault(label, handle)
    fig.legend(handles.values(), handles.keys(), loc="upper right", ncol=3, fontsize=8, frameon=False)
    axes[-1, 0].set_xlabel("turn (across the replay)")
    axes[-1, 0].set_xlim(0.5, max(turns, 1) + 0.5)
    fig.suptitle("Decision probabilities per hook", x=0.02, ha="left")
    fig.tight_layout()
    fig.savefig(path, dpi=130)
    print(f"wrote {path}", file=sys.stderr)


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    ap.add_argument("files", nargs="*", default=["-"], help="decision JSON lines (default: stdin)")
    ap.add_argument("-o", "--output", default="decisions.png", help="image to write (default decisions.png)")
    ap.add_argument("--question", help="plot this question's probability instead of the decision's top probability")
    ap.add_argument("--ascii", action="store_true", help="print a text chart instead of an image (also the fallback without matplotlib)")
    args = ap.parse_args(argv)
    # The text chart uses block characters; a Windows console or pipe defaults to a code page (cp1252) without them.
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")

    hooks, turns = collect(args.files, args.question)
    if args.ascii:
        ascii_chart(hooks, turns, sys.stdout)
        return 0
    try:
        import matplotlib  # noqa: F401
    except ImportError:
        print("matplotlib is not installed; printing a text chart (pip install matplotlib for an image)", file=sys.stderr)
        ascii_chart(hooks, turns, sys.stdout)
        return 0
    if not hooks:
        print("no decisions to plot", file=sys.stderr)
        return 1
    draw(hooks, turns, args.output)
    return 0


if __name__ == "__main__":
    sys.exit(main())
