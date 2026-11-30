<script lang="ts">
	import { rangeParam } from '#lib/anchors.ts';
	import { linesHref } from '#lib/links.ts';
	import { selection } from '#lib/selection.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import type { Comment, Explanation, Line, Thread } from '#lib/types.ts';
	import ExplanationBlock from './ExplanationBlock.svelte';
	import InlineThread from './InlineThread.svelte';

	// The literal text of one section: numbered lines, each with its anchor id and its canonical
	// address. Complete without scripts; scripts only add click selection (selection.svelte.ts).
	let {
		billId,
		version,
		sectionId,
		lines,
		highlight = null,
		explanations = [],
		threads = [],
		comments = {},
		open = false
	}: {
		billId: string;
		version: string;
		sectionId: string;
		lines: Line[];
		highlight?: { from: number; to: number } | null;
		/** Explanations of this section; each is shown above the first line it describes. */
		explanations?: Explanation[];
		/** The line comment threads of this section; each shows in line under the last line it targets (M2-20). */
		threads?: Thread[];
		/** The comments of each thread, by thread id. */
		comments?: Record<string, Comment[]>;
		/** Whether review of the bill is open (a reply link shows only then). */
		open?: boolean;
	} = $props();

	// The lines in runs, with the explanations pinned above the first line of a run between runs and the line
	// comment threads below the last line of a run. The text stays in official lists
	// (data-content-class="official"); an explanation is its own platform block and a thread its own user block,
	// so no user text is ever inside an official line. An explanation whose lines are all out of the shown
	// range (a range address) is left out; a thread whose last line is not shown is left out too.
	type Run = {
		pinned: { e: Explanation; i: number }[];
		lines: Line[];
		after: Thread[];
	};
	// A thread the person just wrote shows at once, before the page's own list has it (M2-22).
	const shownThreads = $derived([
		...threads,
		...session.createdThreads.filter(
			(t) =>
				t.anchor.bill === billId &&
				t.anchor.code === version &&
				t.anchor.section === sectionId &&
				!threads.some((x) => x.id === t.id)
		)
	]);
	// The comments of a thread: the page's list, then replies written since that it does not have yet.
	const commentsOf = (t: Thread) => {
		const have = comments[t.id] ?? [t.root];
		const added = (session.createdReplies[t.id] ?? []).filter(
			(c) => !have.some((x) => x.id === c.id)
		);
		return [...have, ...added];
	};
	const runs = $derived.by(() => {
		const first = lines[0]?.n ?? 0;
		const last = lines[lines.length - 1]?.n ?? 0;
		const at = new Map<number, { e: Explanation; i: number }[]>();
		explanations.forEach((e, i) => {
			const from = e.line_from ?? first;
			const to = e.line_to ?? from;
			if (to < first || from > last) return;
			const n = lines.find((l) => l.n >= from)?.n ?? first;
			at.set(n, [...(at.get(n) ?? []), { e, i }]);
		});
		const under = new Map<number, Thread[]>();
		for (const t of shownThreads) {
			if (t.anchor.to < first || t.anchor.to > last) continue;
			// The last shown line that is at or before the thread's last line.
			const n = [...lines].reverse().find((l) => l.n <= t.anchor.to)?.n;
			if (n !== undefined) under.set(n, [...(under.get(n) ?? []), t]);
		}
		const out: Run[] = [];
		let broken = true;
		for (const l of lines) {
			if (out.length === 0 || broken || at.has(l.n))
				out.push({ pinned: at.get(l.n) ?? [], lines: [], after: [] });
			const run = out[out.length - 1];
			run.lines.push(l);
			broken = under.has(l.n);
			if (broken) run.after = under.get(l.n) ?? [];
		}
		return out;
	});
	const whole = (e: Explanation) =>
		!e.provision_id && e.line_from === lines[0]?.n && e.line_to === lines[lines.length - 1]?.n;

	const marked = (n: number) => {
		const s = selection.current;
		if (s && s.sectionId === sectionId) return n >= s.from && n <= s.to;
		return !!highlight && !s && n >= highlight.from && n <= highlight.to;
	};
</script>

{#each runs as run, r (r)}
	{#each run.pinned as p (p.i)}
		<ExplanationBlock explanation={p.e} key="{sectionId}-{p.i}" whole={whole(p.e)} />
	{/each}
	<ol class="m-0 list-none p-0" start={run.lines[0].n} data-content-class="official">
		{#each run.lines as line (line.anchor)}
			<li
				id={line.anchor}
				data-line={line.n}
				data-depth={line.depth}
				class="ln"
				class:ln-on={marked(line.n)}
				style="--d:{line.depth}"
			>
				<a
					href={linesHref({ billId, version, sectionId, from: line.n, to: line.n })}
					class="ln-no"
					aria-label="Address of line {line.n}"
					data-line-number={line.n}
					onclick={(e) => {
						if (e.button !== 0 || e.metaKey || e.ctrlKey) return;
						e.preventDefault();
						selection.pick(sectionId, line.n, e.shiftKey);
					}}
				>
					{line.n}
				</a>
				<span class="ln-text">{line.text}</span>
				{#if line.block_to > line.n}
					<a
						href={linesHref({
							billId,
							version,
							sectionId,
							from: line.n,
							to: line.block_to
						})}
						class="ln-block"
						title="Lines {rangeParam(
							line.n,
							line.block_to
						)}: this line with everything nested under it"
					>
						block
					</a>
				{/if}
			</li>
		{/each}
	</ol>
	{#each run.after as t (t.id)}
		<InlineThread thread={t} comments={commentsOf(t)} {open} />
	{/each}
{/each}
