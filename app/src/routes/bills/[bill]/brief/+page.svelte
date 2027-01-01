<script lang="ts">
	import CountText from '#lib/components/CountText.svelte';
	import { billHref } from '#lib/links.ts';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
	const brief = $derived(data.brief);
	// The words of the reason tags (design/03 § Bill-level signal).
	const reasonWords: Record<string, string> = {
		'too-complex': 'Too complex',
		'unrelated-riders': 'Unrelated riders',
		'disagree-with-policy': 'Disagree with the policy'
	};
</script>

<svelte:head>
	<title>Brief for {data.billId} · PubCommittee</title>
</svelte:head>

<div class="mx-auto max-w-[900px] px-4 py-8 sm:px-6">
	<h1 class="font-display text-2xl font-bold">Brief: {data.billId}</h1>
	<p class="mt-2 text-[15px] text-ink-2">
		What a legislator's office would receive for this bill, built from the latest published counts.
		Nothing is delivered from this page.
		<a class="underline" href={billHref(data.billId)}>Back to the bill</a>
	</p>

	{#if brief === null}
		<p class="mt-6 card p-4" data-testid="brief-empty">
			No counts are published for this bill yet, so there is no brief.
		</p>
	{:else}
		<section
			class="mt-6 card p-4"
			data-testid="brief-header"
			data-content-class={brief.content_class}
		>
			<h2 class="font-display text-lg font-bold">Header</h2>
			<dl class="mt-2 grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-[15px]">
				<dt class="font-semibold">Based on official version</dt>
				<dd>{brief.code}</dd>
				<dt class="font-semibold">Review</dt>
				<dd>{brief.review_state}</dd>
				<dt class="font-semibold">Counts as of batch</dt>
				<dd><time datetime={brief.batch}>{brief.batch}</time></dd>
				<dt class="font-semibold">Total reviewers</dt>
				<dd data-testid="brief-reviewers"><CountText count={brief.reviewers} /></dd>
				{#if brief.threshold !== undefined}
					<dt class="font-semibold">Small-count threshold</dt>
					<dd>counts under {brief.threshold} are not shown</dd>
				{/if}
			</dl>
		</section>

		<section
			class="mt-6 card p-4"
			data-testid="brief-signal"
			data-content-class={brief.content_class}
		>
			<h2 class="font-display text-lg font-bold">Bill-level signal</h2>
			<dl class="mt-2 grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-[15px]">
				<dt class="font-semibold">Support</dt>
				<dd data-testid="signal-support">
					<CountText count={brief.bill_signal.support} showShare />
				</dd>
				<dt class="font-semibold">Oppose</dt>
				<dd data-testid="signal-oppose">
					<CountText count={brief.bill_signal.oppose} showShare />
				</dd>
			</dl>
			<h3 class="mt-4 font-semibold">Reasons given with an oppose</h3>
			<ul class="mt-1 list-disc pl-5 text-[15px]" data-testid="brief-reasons">
				{#each brief.oppose_reasons as r (r.reason)}
					<li data-reason={r.reason}>
						{reasonWords[r.reason] ?? r.reason}: <CountText
							count={r.count}
							showShare
							of="opposers"
						/>
					</li>
				{/each}
			</ul>
			<h3 class="mt-4 font-semibold">Sections tagged as riders</h3>
			{#if brief.rider_sections.length === 0}
				<p class="mt-1 text-[15px] text-ink-2">No section has a published rider tag count.</p>
			{:else}
				<ul class="mt-1 list-disc pl-5 text-[15px]" data-testid="brief-riders">
					{#each brief.rider_sections as r (r.section_id)}
						<li data-content-class={r.heading.content_class}>
							{r.heading.text}: <CountText count={r.tags} showShare of="opposers" />
						</li>
					{/each}
				</ul>
			{/if}
		</section>

		<section class="mt-6" data-testid="brief-suggestions">
			<h2 class="font-display text-lg font-bold">Suggested edits</h2>
			{#if brief.suggestions.length === 0}
				<p class="mt-2 text-[15px] text-ink-2">No suggested edit has reached the brief minimum.</p>
			{/if}
			{#each brief.suggestions as x (x.suggestion_id)}
				<article class="mt-4 card p-4" data-testid="brief-item" data-suggestion={x.suggestion_id}>
					<h3 class="font-semibold" data-content-class={x.short_form.content_class}>
						{x.short_form.text}
					</h3>
					<p class="mt-1 text-sm text-ink-2">
						Against official version {x.anchor.code}, section {x.anchor.section}, lines {x.anchor
							.from}-{x.anchor.to}.
					</p>
					<div class="mt-3 grid gap-3 sm:grid-cols-2">
						<div data-content-class={x.bill_text.content_class}>
							<h4 class="text-sm font-semibold">Bill text (official)</h4>
							<p class="mt-1 text-[15px] whitespace-pre-line">{x.bill_text.text}</p>
						</div>
						<div data-content-class={x.replacement.content_class}>
							<h4 class="text-sm font-semibold">
								Suggested replacement (written by a participant)
							</h4>
							<blockquote
								class="mt-1 border-l-2 border-line-strong pl-3 text-[15px] whitespace-pre-line"
							>
								{x.replacement.text}
							</blockquote>
							<p class="text-sm text-ink-2">{x.replacement.author_pseudonym}</p>
						</div>
					</div>
					<div class="mt-3" data-content-class={x.reason.content_class}>
						<h4 class="text-sm font-semibold">Why (in the author's words)</h4>
						<blockquote
							class="mt-1 border-l-2 border-line-strong pl-3 text-[15px] whitespace-pre-line"
						>
							{x.reason.text}
						</blockquote>
						<p class="text-sm text-ink-2">{x.reason.author_pseudonym}</p>
					</div>
					<dl class="mt-3 grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-[15px]">
						<dt class="font-semibold">Support, whole jurisdiction</dt>
						<dd data-testid="item-support"><CountText count={x.support} showShare /></dd>
						<dt class="font-semibold">Steward review</dt>
						<dd>{x.steward_review}</dd>
						<dt class="font-semibold">Status</dt>
						<dd>{x.status}</dd>
					</dl>
					{#if x.competing !== undefined && x.competing.length > 0}
						<h4 class="mt-3 text-sm font-semibold">Competing suggestions on the same lines</h4>
						<ul class="mt-1 list-disc pl-5 text-[15px]">
							{#each x.competing as c (c.suggestion_id)}
								<li><CountText count={c.support} /> support ({c.suggestion_id})</li>
							{/each}
						</ul>
					{/if}
					{#if x.top_concern !== undefined}
						<div
							class="mt-3"
							data-testid="top-concern"
							data-content-class={x.top_concern.content_class}
						>
							<h4 class="text-sm font-semibold">Top concern on this section (quoted)</h4>
							<blockquote
								class="mt-1 border-l-2 border-line-strong pl-3 text-[15px] whitespace-pre-line"
							>
								{x.top_concern.text}
							</blockquote>
							<p class="text-sm text-ink-2">{x.top_concern.author_pseudonym}</p>
						</div>
					{/if}
				</article>
			{/each}
		</section>

		<section
			class="mt-6 card p-4"
			data-testid="brief-disclosure"
			data-content-class={brief.disclosure.content_class}
		>
			<h2 class="font-display text-lg font-bold">Coverage disclosure</h2>
			<p class="mt-2 text-[15px]">{brief.disclosure.text}</p>
		</section>
	{/if}
</div>
