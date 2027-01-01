<script lang="ts">
	import { diffWords } from '#lib/diff.ts';

	// A suggested edit against the official words: a literal side-by-side, word by word (design/01, design/03).
	// The official side is `official`; the replacement is `user` text and stays in its own column. With `clamp`
	// a long pair is collapsed to a common height with a control that expands it (a <details>: no script).
	let {
		before,
		after,
		beforeLabel = 'Bill text',
		afterLabel = 'Suggested replacement',
		clamp = false
	}: {
		before: string;
		after: string;
		beforeLabel?: string;
		afterLabel?: string;
		clamp?: boolean;
	} = $props();

	const parts = $derived(diffWords(before, after));
	// Long enough that the common height would hide some of it (about eight lines of a half-width column).
	const long = $derived(clamp && Math.max(before.length, after.length) > 420);
</script>

<div class={clamp ? 'clamp' : ''} data-long={long} data-testid="side-by-side">
	<div class={clamp ? 'clamp-body' : ''}>
		<div class="grid md:grid-cols-2">
			<div class="border-line px-4 py-3 md:border-r" data-content-class="official">
				<div class="mb-2 eyebrow">{beforeLabel}</div>
				<p class="m-0 font-serif text-base leading-[1.7] whitespace-pre-line">
					{#each parts as p, i (i)}
						{#if p.kind === 'eq'}{p.text}{:else if p.kind === 'del'}<del
								class="bg-del text-del-ink decoration-2"
							>
								{p.text}
							</del>{/if}
					{/each}
				</p>
			</div>
			<div class="bg-support-soft/40 px-4 py-3" data-content-class="user">
				<div class="mb-2 eyebrow">{afterLabel}</div>
				<p class="m-0 font-serif text-base leading-[1.7] whitespace-pre-line">
					{#if after.trim() === ''}
						<em class="font-sans text-sm text-muted">Delete these lines.</em>
					{/if}
					{#each parts as p, i (i)}
						{#if p.kind === 'eq'}{p.text}{:else if p.kind === 'ins'}<ins
								class="bg-support-tint text-ins-ink decoration-2"
							>
								{p.text}
							</ins>{/if}
					{/each}
				</p>
			</div>
		</div>
	</div>
	{#if long}
		<details class="clamp-more px-4 pb-2" data-testid="expand">
			<summary><span class="more">See more</span><span class="less">See less</span></summary>
		</details>
	{/if}
</div>
