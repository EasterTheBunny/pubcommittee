<script lang="ts">
	import { rangeLabel } from '#lib/anchors.ts';
	import { threadHref } from '#lib/links.ts';
	import type { Comment, Thread } from '#lib/types.ts';
	import WriteLink from './WriteLink.svelte';

	// A line comment thread, in line in the bill text under the last line it targets, as the demo does (M2-20).
	// Comments are `user` text under the author's pseudonym for this bill; the whole chain shows for now
	// (M2-21 collapses long chains). The thread's own page has the flag, withdraw, and share controls.
	let { thread, comments, open }: { thread: Thread; comments: Comment[]; open: boolean } = $props();
</script>

<div class="thread" data-content-class="user" data-thread={thread.id} data-testid="inline-thread">
	<div
		class="flex flex-wrap items-center gap-2 border-b border-line bg-subtle px-3.5 py-2 text-[13px] text-muted"
	>
		<span>
			Line comments on {rangeLabel(thread.anchor.from, thread.anchor.to)}{thread.stale
				? ' · lines changed since'
				: ''}
		</span>
		<a class="ml-auto" href={threadHref(thread.id)}>Open the thread</a>
	</div>
	{#each comments as c, i (c.id)}
		<div class="border-b border-line-soft px-3.5 py-3 {i > 0 ? 'pl-7' : ''}" data-comment={c.id}>
			<div class="text-[13px]">
				<strong>{c.author_pseudonym}</strong>
				<span class="text-faint">· {c.day}</span>
			</div>
			{#if c.state === 'visible'}
				<div class="mt-1 whitespace-pre-line">{c.body}</div>
			{:else}
				<div class="mt-1 text-muted">This comment was {c.state}.</div>
			{/if}
		</div>
	{/each}
	{#if open}
		<div class="px-3.5 py-2.5">
			<WriteLink op="reply" params={{ id: thread.id }} class="btn-ghost">Reply</WriteLink>
		</div>
	{/if}
</div>
