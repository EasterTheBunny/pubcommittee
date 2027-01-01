<script lang="ts">
	import { rangeLabel } from '#lib/anchors.ts';
	import ShareBox from '#lib/components/ShareBox.svelte';
	import ShareMeta from '#lib/components/ShareMeta.svelte';
	import WriteLink from '#lib/components/WriteLink.svelte';
	import WrittenHere from '#lib/components/WrittenHere.svelte';
	import { billHref, linesHref, suggestionHref } from '#lib/links.ts';
	import { loadOwned, type OwnedRef, session } from '#lib/session.svelte.ts';
	import { page } from '$app/state';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
	const t = $derived(data.thread);
	// Which comments the person wrote (M2-19): withdraw shows to the author, flag to everyone else.
	const commentRef = (id: string): OwnedRef => ({ kind: 'comment', id });
	$effect(() => {
		if (session.signedIn) {
			void loadOwned(
				page.data.writeApi as string,
				[data.thread.root, ...data.replies].map((c) => commentRef(c.id))
			);
		}
	});
	const a = $derived(t.anchor);
	const anchorHref = $derived(
		linesHref({ billId: a.bill, version: a.code, sectionId: a.section, from: a.from, to: a.to })
	);
</script>

<ShareMeta card={data.card} />

<svelte:head>
	<title>Comment thread on {data.bill.title} · PubCommittee</title>
</svelte:head>

<div class="mx-auto max-w-[900px] px-4 py-6 sm:px-6">
	<nav aria-label="Breadcrumb" class="text-sm text-muted">
		<a href={billHref(data.bill.id)}>{data.bill.title}</a> /
		<a href={billHref(data.bill.id, a.code)}>{data.where.versionLabel}</a>
	</nav>
	<!-- The details on the left, the share control on the right, above the bill text (M2-24, as M2-22 did for lines
	     and suggested edits). -->
	<div class="mt-2 flex flex-wrap items-start gap-x-4 gap-y-2" data-testid="thread-head">
		<div class="min-w-0 flex-[1_1_20rem]">
			<h1 class="font-display text-xl font-bold sm:text-2xl">
				Comment thread, {data.where.sectionLabel}
				{data.where.heading}, {rangeLabel(a.from, a.to)}
			</h1>
			<p class="mt-1 text-sm text-muted">
				{t.reply_count} replies{#if t.stale}; the lines changed in a later version{/if}.
				<a href={anchorHref}>Open these lines</a>
				{#if t.suggestion_id}
					· This is the comment thread of
					<a href={suggestionHref(t.suggestion_id)} data-testid="thread-suggestion-link">
						a suggested edit
					</a>.
				{/if}
			</p>
			<WrittenHere ops={['comment']} />
		</div>
		<ShareBox card={data.card} />
	</div>

	{#if t.state !== 'visible'}
		<p class="mt-4 card p-4" data-testid="item-gone">
			This thread was {t.state}. Its address still works; its text is not shown.
		</p>
	{:else}
		<section class="mt-4 card p-4" data-content-class="official" aria-label="Bill text">
			<h2 class="eyebrow">Bill text (official, version {a.code})</h2>
			<ol class="mt-1 text-[15px]" data-testid="anchored-lines">
				{#each data.lines as l (l.n)}
					<li class="whitespace-pre-line">{l.text}</li>
				{/each}
			</ol>
		</section>

		<section class="mt-4 flex flex-col gap-3" aria-label="Comments" data-testid="comments">
			{#each [t.root, ...data.replies] as c (c.id)}
				<article class="card p-4" data-content-class="user" data-comment={c.id}>
					<h2 class="eyebrow">Written by a participant ({c.author_pseudonym})</h2>
					{#if c.state === 'visible'}
						<blockquote
							class="mt-1 border-l-2 border-line-strong pl-3 text-[15px] whitespace-pre-line"
						>
							{c.body}
						</blockquote>
					{:else}
						<p class="mt-1 text-sm">This comment was {c.state}.</p>
					{/if}
					{#if c.state === 'visible'}
						<p class="mt-2 flex flex-wrap items-center gap-2 text-sm" data-testid="comment-actions">
							<WriteLink
								op="flag"
								params={{ target: `comment/${c.id}` }}
								class="btn-ghost"
								who="other"
								owns={commentRef(c.id)}
							>
								Flag
							</WriteLink>
							<WriteLink
								op="withdraw-comment"
								params={{ id: c.id }}
								class="btn-ghost"
								who="author"
								owns={commentRef(c.id)}
							>
								Withdraw (yours)
							</WriteLink>
							<WriteLink
								op="remove"
								params={{ target: `comment/${c.id}` }}
								class="btn-ghost"
								who="moderator"
							>
								Moderator: remove
							</WriteLink>
							<WriteLink
								op="suspend"
								params={{ target: `comment/${c.id}` }}
								class="btn-ghost"
								who="moderator"
							>
								Moderator: suspend the author
							</WriteLink>
						</p>
					{/if}
				</article>
			{/each}
		</section>
		<p class="mt-3 flex flex-wrap gap-2" data-testid="thread-actions">
			<WriteLink op="reply" params={{ id: t.id }}>Reply</WriteLink>
		</p>
	{/if}
</div>
