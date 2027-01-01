<script lang="ts">
	import { rangeLabel } from '#lib/anchors.ts';
	import ShareBox from '#lib/components/ShareBox.svelte';
	import SideBySide from '#lib/components/SideBySide.svelte';
	import StewardHistory from '#lib/components/StewardHistory.svelte';
	import CountText from '#lib/components/CountText.svelte';
	import ShareMeta from '#lib/components/ShareMeta.svelte';
	import WriteLink from '#lib/components/WriteLink.svelte';
	import WrittenHere from '#lib/components/WrittenHere.svelte';
	import { stewardFixPending } from '#lib/problems.ts';
	import { billHref, linesHref, suggestionHref, threadHref } from '#lib/links.ts';
	import {
		loadFix,
		loadOwned,
		session,
		type OwnedRef,
		type WordingFix
	} from '#lib/session.svelte.ts';
	import { page } from '$app/state';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
	const s = $derived(data.suggestion);
	// Which of the items on this page the person wrote (M2-19): author-only controls show to them alone.
	const mine = $derived<OwnedRef>({ kind: 'suggestion', id: s.id });
	const commentRef = (id: string): OwnedRef => ({ kind: 'comment', id });
	$effect(() => {
		if (session.signedIn) {
			void loadOwned(page.data.writeApi as string, [
				mine,
				...data.comments.map((c) => commentRef(c.id))
			]);
		}
	});
	// The steward's offered wording, read only by the author and only while a fix is pending (M2-24): the page the
	// server renders (shared, cached) never has it.
	let fix = $state<WordingFix | null>(null);
	$effect(() => {
		fix = null;
		if (session.hasFix(mine) && session.canSee('author', mine)) {
			void loadFix(page.data.writeApi as string, s.id).then((f) => (fix = f));
		}
	});
	const stewardWords: Record<string, string> = {
		'not-reviewed': 'not reviewed',
		'well-formed': 'well formed',
		'wording-fix-pending': 'wording fix pending'
	};
	// A group of controls shows its heading only while one of its controls shows.
	const showAuthor = $derived(session.canSee('author', mine));
	const showOther = $derived(session.canSee('other', mine));
	const showStaff = $derived(session.canSee('steward') || session.canSee('moderator'));
	const fixPending = $derived(s.steward_review === 'wording-fix-pending');
	const a = $derived(s.anchor);
	// A revision starts from the words as they are, so an additive revision only adds. Long text is not
	// carried in the address; the form then starts empty and says so.
	const revise = $derived({
		id: s.id,
		base_revision: s.revision,
		...((s.title ?? '').length + (s.replacement ?? '').length + (s.reason ?? '').length < 1500
			? { title: s.title ?? '', replacement: s.replacement ?? '', reason: s.reason ?? '' }
			: {})
	});
	const anchorHref = $derived(
		linesHref({ billId: a.bill, version: a.code, sectionId: a.section, from: a.from, to: a.to })
	);
</script>

<ShareMeta card={data.card} />

<svelte:head>
	<title>Suggested edit on {data.bill.title} · PubCommittee</title>
</svelte:head>

<div class="mx-auto max-w-[900px] px-4 py-6 sm:px-6">
	<nav aria-label="Breadcrumb" class="text-sm text-muted">
		<a href={billHref(data.bill.id)}>{data.bill.title}</a> /
		<a href={billHref(data.bill.id, a.code)}>{data.where.versionLabel}</a>
	</nav>
	<!-- The details on the left, the share control on the right, above the bill text (M2-22). -->
	<div class="mt-2 flex flex-wrap items-start gap-x-4 gap-y-2" data-testid="suggestion-head">
		<div class="min-w-0 flex-[1_1_20rem]">
			<h1 class="font-display text-xl font-bold sm:text-2xl">
				Suggested edit, {data.where.sectionLabel}
				{data.where.heading}, {rangeLabel(a.from, a.to)}
			</h1>
			<p class="mt-1 text-sm text-muted">
				Status {s.status}{#if s.stale}; the lines changed in a later version{/if}.
				<a href={anchorHref}>Open these lines</a>
			</p>
			<p class="mt-1 text-sm" data-testid="steward-status">
				Steward review: {stewardWords[s.steward_review ?? 'not-reviewed'] ?? 'not reviewed'}.
			</p>
			{#if (s.steward_actions ?? []).length > 0}
				<h2 class="mt-2 eyebrow">Steward history</h2>
				<StewardHistory actions={s.steward_actions ?? []} />
			{/if}
			{#if s.edited}
				<p class="mt-1 text-sm" data-testid="edited-note">
					<span class="chip border border-oppose-line bg-oppose-soft text-oppose-ink">Edited</span>
					The author changed this after other people supported or commented on it, and they were told.
					<a href={suggestionHref(s.id) + '/revisions'} data-testid="revision-history-link">
						See every revision
					</a>.
				</p>
			{/if}
			<WrittenHere ops={['suggest']} />
		</div>
		<ShareBox card={data.card} />
	</div>

	{#if s.combined_into}
		<p class="mt-3 text-sm" data-testid="combined-note">
			Combined into <a href={suggestionHref(s.combined_into)}>another suggested edit</a>.
		</p>
	{/if}

	{#if s.state !== 'visible'}
		<p class="mt-4 card p-4" data-testid="item-gone">
			This suggested edit was {s.state}. Its address still works; its text is not shown.
		</p>
	{:else}
		<section class="mt-4 overflow-hidden card" aria-label="The edit against the official words">
			<div class="px-4 pt-3" data-content-class="user" data-testid="suggestion-user">
				<h2 class="eyebrow">Written by a participant ({s.author_pseudonym})</h2>
				<h3 class="mt-2 font-semibold">{s.title}</h3>
			</div>
			<div data-testid="anchored-lines">
				<SideBySide
					before={data.lines.map((l) => l.text).join('\n')}
					after={s.replacement ?? ''}
					beforeLabel="Bill text (official, version {a.code})"
				/>
			</div>
			<div
				class="border-t border-line px-4 py-3"
				data-content-class="user"
				data-testid="suggestion-reason"
			>
				<h4 class="text-sm font-semibold">Why</h4>
				<blockquote class="mt-1 border-l-2 border-line-strong pl-3 text-[15px] whitespace-pre-line">
					{s.reason}
				</blockquote>
			</div>
		</section>

		<section class="mt-4 card p-4" aria-label="Support" data-testid="support-box">
			<h2 class="eyebrow">Support</h2>
			{#if data.count}
				<p class="mt-1 text-sm" data-testid="support-count">
					<CountText count={data.count} showShare /> supporting, as of the batch published
					{data.count.batch?.slice(0, 16).replace('T', ' ')} UTC. Counts change only when a batch is published.
				</p>
			{:else}
				<p class="mt-1 text-sm text-muted" data-testid="support-count">
					No count is published yet. Counts appear when a batch is published.
				</p>
			{/if}
			<p class="mt-2 flex flex-wrap items-center gap-2">
				<WriteLink op="support" params={{ id: s.id }} toggle={{ kind: 'support', id: s.id }}>
					Support this suggested edit
				</WriteLink>
				<WriteLink
					op="unsupport"
					params={{ id: s.id }}
					toggle={{ kind: 'support', id: s.id, withdraw: true }}
				>
					Withdraw my support
				</WriteLink>
			</p>
			<p class="mt-2 text-xs text-muted">
				Its author may revise it at any time. A revision after people took part is shown as edited,
				and supporters keep their support.
			</p>
		</section>

		{#if fix}
			<section
				class="mt-4 card p-4"
				aria-label="A steward offered a wording fix"
				data-testid="wording-fix-offer"
			>
				<h2 class="eyebrow">A steward offered a wording fix</h2>
				<p class="mt-1 text-sm text-muted">
					Only you can see this until you accept it. Accepting publishes it as a new revision;
					supporters keep their support.
				</p>
				<div data-content-class="user" data-testid="wording-fix-text">
					<p class="mt-2 text-sm"><strong>Title:</strong> {s.title} → {fix.title}</p>
					<SideBySide
						before={s.replacement ?? ''}
						after={fix.replacement}
						beforeLabel="Your words now"
					/>
					<p class="mt-2 text-sm"><strong>Why:</strong> {s.reason} → {fix.reason}</p>
				</div>
				<p class="mt-2 flex flex-wrap items-center gap-2">
					<WriteLink op="wording-fix" params={{ id: s.id }} who="author" owns={mine}>
						Decide on the offered wording fix
					</WriteLink>
				</p>
			</section>
		{/if}

		<section
			class="mt-4 card p-4"
			aria-label="Comments on this suggested edit"
			data-testid="suggestion-comments"
		>
			<h2 class="eyebrow">Comments on this suggested edit</h2>
			{#if data.comments.length === 0}
				<p class="mt-2 text-sm text-muted" data-testid="suggestion-comments-empty">
					No comments yet.
				</p>
			{:else}
				<ul class="mt-2 flex flex-col gap-3" data-testid="comments">
					{#each data.comments as c (c.id)}
						<li data-content-class="user" data-comment={c.id}>
							<span class="eyebrow">Written by a participant ({c.author_pseudonym})</span>
							{#if c.state === 'visible'}
								<blockquote
									class="mt-1 border-l-2 border-line-strong pl-3 text-[15px] whitespace-pre-line"
								>
									{c.body}
								</blockquote>
								<p
									class="mt-1 flex flex-wrap items-center gap-2 text-sm"
									data-testid="comment-actions"
								>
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
								</p>
							{:else}
								<p class="mt-1 text-sm">This comment was {c.state}.</p>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
			<p class="mt-3 flex flex-wrap items-center gap-2">
				<WriteLink op="suggestion-comment" params={{ id: s.id }}>
					Comment on this suggested edit
				</WriteLink>
				{#if data.thread}
					<a href={threadHref(data.thread.id)} data-testid="suggestion-thread-link">
						Open the thread
					</a>
				{/if}
			</p>
		</section>

		<section class="mt-4 card p-4" aria-label="Your options" data-testid="suggestion-actions">
			{#if showAuthor}
				<h2 class="eyebrow">If you wrote it</h2>
				<p class="mt-2 flex flex-wrap items-center gap-2" data-testid="author-actions">
					<WriteLink op="revise" params={revise} who="author" owns={mine}>Revise</WriteLink>
					<WriteLink op="withdraw-suggestion" params={{ id: s.id }} who="author" owns={mine} alone>
						Withdraw
					</WriteLink>
				</p>
			{/if}
			{#if showOther}
				<h2 class="mt-4 eyebrow">Anyone else</h2>
				<p class="mt-2 flex flex-wrap items-center gap-2" data-testid="other-actions">
					<WriteLink op="flag" params={{ target: `suggestion/${s.id}` }} who="other" owns={mine}>
						Flag for moderators
					</WriteLink>
				</p>
			{/if}
			{#if showStaff}
				<h2 class="mt-4 eyebrow">Stewards and moderators</h2>
				<p class="mt-2 flex flex-wrap items-center gap-2" data-testid="staff-actions">
					{#if fixPending}
						<!-- While a wording fix waits for the author, the steward panel says so instead of the actions (M2-26). -->
						{#if session.canSee('steward')}
							<span class="text-sm" role="status" data-testid="steward-fix-pending">
								{stewardFixPending}
							</span>
						{/if}
					{:else}
						<WriteLink op="steward" params={{ id: s.id }} who="steward">Steward action</WriteLink>
					{/if}
					<WriteLink op="remove" params={{ target: `suggestion/${s.id}` }} who="moderator">
						Moderator: remove
					</WriteLink>
					<WriteLink op="suspend" params={{ target: `suggestion/${s.id}` }} who="moderator">
						Moderator: suspend the author
					</WriteLink>
				</p>
			{/if}
		</section>
	{/if}
</div>
