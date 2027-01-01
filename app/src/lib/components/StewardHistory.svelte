<script lang="ts">
	import WriteLink from '#lib/components/WriteLink.svelte';
	import type { StewardHistoryEntry } from '#lib/types.ts';

	// A suggested edit's steward history (M2-25): the public log entries of its steward actions, oldest first. Each
	// has its date, the steward's public role id, the action, and the steward's optional note. The author's decision
	// on a wording fix is an entry too, said by "the author" with no role id (M2-26). The note is `user`
	// text, said under the role id (never a name); a moderator may remove it, and the entry then says so while the
	// action stands. Server-rendered from read-api, so it is the same with and without scripts. `latest` shows only
	// the newest action (the section's suggested edits list); the controls on a note are on the full history.
	let { actions = [], latest = false }: { actions?: StewardHistoryEntry[]; latest?: boolean } =
		$props();
	const shown = $derived(latest ? actions.slice(-1) : actions);
</script>

{#if shown.length > 0}
	<ol
		class="m-0 flex list-none flex-col gap-2 p-0"
		aria-label={latest ? 'Latest steward action' : 'Steward history'}
		data-testid={latest ? 'steward-latest' : 'steward-history'}
	>
		{#each shown as e (e.id)}
			<li class="text-sm" data-testid="steward-entry" data-entry={e.id}>
				<time datetime={e.at}>{e.at}</time>
				·
				{#if !e.by_author}<span data-testid="steward-role">{e.actor_role}</span>{/if}
				<span data-testid="steward-action">{e.action}</span>
				{#if e.note}
					<blockquote
						class="mt-1 border-l-2 border-line-strong pl-3 whitespace-pre-line"
						data-content-class={e.note.content_class}
						data-testid="steward-note"
					>
						<span class="eyebrow">Steward note, from {e.actor_role ?? 'a steward'}</span>
						<br />
						{e.note.text}
					</blockquote>
					{#if !latest}
						<span class="flex flex-wrap items-center gap-2">
							<WriteLink
								op="flag"
								params={{ target: `steward-note/${e.id}` }}
								class="btn-ghost"
								who="other"
							>
								Flag this note
							</WriteLink>
							<WriteLink
								op="remove"
								params={{ target: `steward-note/${e.id}` }}
								class="btn-ghost"
								who="moderator"
							>
								Moderator: remove the note
							</WriteLink>
						</span>
					{/if}
				{:else if e.note_removed}
					<p class="mt-1 text-muted" data-testid="steward-note-removed">
						Note removed by a moderator. The action stands.
					</p>
				{/if}
			</li>
		{/each}
	</ol>
{/if}
