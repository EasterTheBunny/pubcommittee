<script lang="ts">
	import { goto, invalidateAll } from '$app/navigation';
	import { page } from '$app/state';
	import { publicContentWarning } from '#lib/warning.ts';
	import {
		loadMine,
		session,
		suggestionLimit,
		writeCall,
		type OwnedRef,
		type Who
	} from '#lib/session.svelte.ts';
	import {
		formHref,
		selectedByList,
		selectedByMarker,
		writtenNotices,
		type FormOp,
		type Toggle
	} from '#lib/write.ts';
	import type { Comment, Thread } from '#lib/types.ts';
	import { problemMessage } from '#lib/problems.ts';
	import { visibleFields, writeOps, type Choice, type Values } from '#lib/writeOps.ts';
	import { onMount, type Snippet } from 'svelte';

	// A link to a write-api form (M2-15). It works without scripts: write-api shows the form with the
	// person's anti-forgery token (or the sign-in choice), then sends them back to this page. With scripts,
	// and when the person is signed in, the same link opens the form in place and sends the write by fetch;
	// when a call fails it goes to the write-api form page instead.
	//
	// M2-19: with scripts, after `GET /v1/me`, only the controls the person may use stay (`who`; `owns` names
	// the item for author-only controls). Every control shows a pressed and a busy state in CSS and the
	// result at the control, in an aria-live status. A toggle (`toggle`) shows `aria-pressed`: with scripts
	// from the person's own list, without them from the `written` marker of the return address.
	let {
		op,
		params = {},
		class: cls = 'btn-secondary',
		who = 'anyone',
		owns,
		toggle,
		prefill,
		choices,
		alone = false,
		children
	}: {
		op: FormOp;
		params?: Record<string, string | number>;
		class?: string;
		who?: Who;
		owns?: OwnedRef;
		toggle?: Toggle;
		/** Words the in-page form starts with; not in the address, so a long text never makes a long link (M2-22). */
		prefill?: Record<string, string>;
		/** The check boxes the page gives a `checks` field (the sections of the latest version), by field name. */
		choices?: Record<string, Choice[]>;
		/** The control withdraws a suggested edit: it shows only while the author may (M2-22, decision 7). */
		alone?: boolean;
		children: Snippet;
	} = $props();

	// The page to return to: this address without the `written` marker, and with the same origin the host serves.
	const next = $derived.by(() => {
		const u = new URL(page.url.href);
		u.searchParams.delete('written');
		u.searchParams.delete('item');
		u.hash = '';
		return u.toString();
	});
	const api = $derived(page.data.writeApi as string);
	const href = $derived(formHref(api, op, params, next));
	const spec = $derived(writeOps[op]);
	const fields = $derived(spec ? visibleFields(spec) : []);
	// The line limit of a suggested edit is write-api's setting, not a number written here (M2-19).
	const hint = $derived.by(() => {
		const n = suggestionLimit();
		const text =
			n > 0
				? `A suggested edit covers at most ${n} lines. A steward may cover more, but more than ${n} lines reads poorly on a phone.`
				: 'A long suggested edit reads poorly on a phone.';
		return (spec?.hint ?? '').replace('{limit}', text);
	});
	const written = $derived(page.url.searchParams.get('written'));
	const writtenItem = $derived(page.url.searchParams.get('item'));
	// The id the return marker names for this control: the item of its path, or of its "<kind>/<id>" target.
	const itemId = $derived(String(params.id ?? String(params.target ?? '').split('/')[1] ?? ''));

	// What the control shows: from the person's own list when scripts know it, else from the return address.
	const selected = $derived.by(() => {
		// A withdraw control is never shown selected: only the control the person used shows it (M2-22).
		if (!toggle || toggle.withdraw) return undefined;
		return (
			selectedByList(toggle, session.signedIn ? session.mine : null) ??
			selectedByMarker(toggle, written, writtenItem)
		);
	});
	// A withdraw control shows only while there is something to withdraw, once that is known.
	const hidden = $derived(
		!session.canSee(who, owns) ||
			(alone && !!owns && session.signedIn && !session.canWithdraw(owns)) ||
			// Every withdraw control is script-only (M2-24, decision 10): it is not drawn until scripts have shown
			// the signed-in person has that signal, support, or request to withdraw. Without scripts the
			// write-api page of their own signals is the way.
			(toggle?.withdraw === true &&
				!(
					session.loaded &&
					session.active &&
					selectedByList({ ...toggle, withdraw: false }, session.mine) === true
				))
	);

	// With scripts, a control that depends on who the person is stays out of sight until that is known.
	const pending = $derived(session.pending(who, owns));

	let dialog = $state<HTMLDialogElement>();
	// A moderator action asks first (M2-26): its button opens a popup (the HTML popover attribute) that says what
	// is about to happen, and only "Confirm" sends.
	let formEl = $state<HTMLFormElement>();
	let confirmEl = $state<HTMLElement>();
	// One popup per control: several controls of one op (a remove on each comment) share a page.
	const uid = $props.id();
	const popId = $derived(`wl-${uid}-confirm`);
	const closeConfirm = () => {
		if (confirmEl?.matches(':popover-open')) confirmEl.hidePopover();
	};
	// A field left empty or wrong is reported on the form, not after the popup opens.
	function askConfirm(e: MouseEvent) {
		if (formEl && !formEl.checkValidity()) {
			e.preventDefault();
			formEl.reportValidity();
		}
	}
	// The dialog is added after load: a server-rendered <dialog> would close an enclosing <p> in the parser.
	let mounted = $state(false);
	onMount(() => (mounted = true));
	let busy = $state(false);
	let error = $state<string | null>(null);
	// The result of an in-page write, at the control (an aria-live status).
	let result = $state<{ text: string; error: boolean } | null>(null);
	const me = Symbol('write-link');
	// Without scripts the return address says the write happened: the same words at the control it was made with.
	const marked = $derived(
		written === op && writtenItem !== null && writtenItem === itemId
			? (writtenNotices[op] ?? null)
			: null
	);
	// Only the latest write on the page shows its result, so a toggle never keeps the words of an older write.
	const shown = $derived(result && session.lastWrite === me ? result : null);
	const status = $derived(shown?.text ?? (result ? '' : (marked ?? '')));
	let values = $state<Values>({});

	// A `checks` field starts from the comma-joined choices of `prefill` (what the person already picked).
	const initial = (): Values =>
		Object.fromEntries(
			(spec?.fields ?? []).map((f) => [
				f.name,
				f.kind === 'checks'
					? (prefill?.[f.name] ?? '').split(',').filter((c) => c !== '')
					: String(params[f.name] ?? prefill?.[f.name] ?? f.options?.[0] ?? '')
			])
		);
	const choicesOf = (f: { name: string; choices?: Choice[] }) =>
		choices?.[f.name] ?? f.choices ?? [];

	function onclick(e: MouseEvent) {
		if (!spec || !session.signedIn) return; // the plain link: sign-in or the form page
		if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
		e.preventDefault();
		error = null;
		result = null;
		values = initial();
		if (fields.length === 0) void submit();
		else dialog?.showModal();
	}

	// A toggle is a button to assistive technology; a link takes the space key as a click too.
	function onkeydown(e: KeyboardEvent) {
		if (toggle && e.key === ' ') {
			e.preventDefault();
			(e.currentTarget as HTMLElement).click();
		}
	}

	function leave() {
		location.href = href;
	}

	async function submit(e?: SubmitEvent) {
		e?.preventDefault();
		if (!spec || busy) return;
		closeConfirm();
		busy = true;
		error = null;
		const r = await writeCall(api, spec, values);
		busy = false;
		if (r.kind === 'fallback') return leave();
		if (r.kind === 'problem') {
			error = problemMessage(op, r.problem.status, r.problem.barrier, r.problem.detail);
			result = { text: error, error: true };
			session.lastWrite = me;
			return;
		}
		dialog?.close();
		const body = r.body as { id?: string } | null;
		const id = body?.id;
		if (op === 'comment' && id) {
			// A new comment thread stays on the page: it shows in line under its last line at once. Without
			// scripts the form still goes to the new thread's page (M2-22).
			session.addThread(r.body as Thread);
		} else if (spec.created && id) {
			// The new page shows the item; the feedback comes from the address, as on the form path.
			await goto(`/${spec.created}s/${encodeURIComponent(id)}?written=${op}`);
			return;
		}
		if (op === 'reply' && id) session.addReply(String(params.id), r.body as Comment);
		result = { text: writtenNotices[op] ?? 'Done.', error: false };
		session.lastWrite = me;
		await Promise.all([invalidateAll(), loadMine(api)]);
	}
</script>

{#if !hidden}
	<a
		{href}
		class={cls}
		data-write={op}
		rel="nofollow"
		role={toggle ? 'button' : undefined}
		aria-pressed={selected === undefined ? undefined : selected}
		aria-busy={busy ? 'true' : undefined}
		data-pending={pending ? 'true' : undefined}
		{onclick}
		{onkeydown}
	>
		{@render children()}
	</a>
{/if}
<!-- The result of a write, at the control; it stays after the control goes (the withdraw link of a signal just withdrawn). -->
{#if !hidden || status}
	<span
		class={status ? 'write-status' : 'sr-only'}
		aria-live="polite"
		data-testid="write-status"
		data-op={op}
		data-error={shown?.error ? 'true' : undefined}
	>
		{status}
	</span>
{/if}

{#if spec && mounted && !hidden}
	<dialog
		bind:this={dialog}
		class="m-auto w-[min(40rem,92vw)] rounded-lg border border-line bg-card p-5 text-ink backdrop:bg-black/40"
		aria-labelledby="wl-{op}-title"
		data-testid="write-dialog"
		data-op={op}
	>
		<h2 id="wl-{op}-title" class="font-display text-xl font-bold">{spec.title}</h2>
		{#if spec.content}
			<p
				class="mt-3 rounded-lg border border-line bg-paper p-3 text-sm"
				data-testid="public-warning"
			>
				{publicContentWarning}
			</p>
		{/if}
		{#if spec.hint}
			<p class="mt-3 text-sm text-muted" data-testid="form-hint">{hint}</p>
		{/if}
		{#if error}
			<p class="mt-3 text-sm" role="alert" data-testid="form-error">{error}</p>
		{/if}
		<form class="mt-3 grid gap-3" onsubmit={submit} bind:this={formEl}>
			{#each fields as f (f.name)}
				{#if f.kind === 'checks'}
					{@const list = choicesOf(f)}
					{#if list.length > 0}
						<fieldset class="checks {f.name}" data-testid="checks-{f.name}">
							<legend>{f.label}</legend>
							{#each list as c (c.value)}
								<label class="check">
									<input
										type="checkbox"
										name={f.name}
										value={c.value}
										bind:group={values[f.name] as string[]}
									/>
									{c.label}
								</label>
							{/each}
						</fieldset>
					{/if}
				{:else}
					<label class="grid gap-1 text-sm font-semibold">
						{f.label}
						{#if f.kind === 'textarea'}
							<textarea
								class="min-h-28 rounded border border-line p-2 font-normal"
								bind:value={values[f.name]}
								required={f.required}
								maxlength={f.limit}></textarea>
						{:else if f.kind === 'select'}
							<select
								class="rounded border border-line p-2 font-normal"
								bind:value={values[f.name]}
								required={f.required}
							>
								{#each f.options ?? [] as o (o)}
									<option value={o}>{o === '' ? 'Choose one' : o}</option>
								{/each}
							</select>
						{:else}
							<input
								class="rounded border border-line p-2 font-normal"
								type={f.kind}
								min={f.kind === 'number' ? 1 : undefined}
								bind:value={values[f.name]}
								required={f.required}
								maxlength={f.limit}
							/>
						{/if}
					</label>
				{/if}
			{/each}
			<div class="flex flex-wrap gap-2">
				{#if spec.confirm}
					<!-- A disabled first submit button keeps Enter in a field from sending without the popup. -->
					<button type="submit" disabled hidden tabindex="-1" aria-hidden="true"></button>
					<button
						type="button"
						class="btn-primary"
						popovertarget={popId}
						popovertargetaction="show"
						onclick={askConfirm}
						disabled={busy}
						aria-busy={busy ? 'true' : undefined}
						data-testid="confirm-open"
					>
						{spec.button}
					</button>
					<div
						id={popId}
						popover="auto"
						role="alertdialog"
						aria-label="Confirm"
						class="confirm-popover"
						data-testid="confirm-popup"
						bind:this={confirmEl}
					>
						<p class="text-sm">{spec.confirm(values)}</p>
						<div class="mt-3 flex flex-wrap gap-2">
							<button type="submit" class="btn-primary" data-testid="confirm-yes">Confirm</button>
							<button
								type="button"
								class="btn-secondary"
								popovertarget={popId}
								popovertargetaction="hide"
							>
								Cancel
							</button>
						</div>
					</div>
				{:else}
					<button
						type="submit"
						class="btn-primary"
						disabled={busy}
						aria-busy={busy ? 'true' : undefined}
					>
						{spec.button}
					</button>
				{/if}
				<button type="button" class="btn-secondary" onclick={() => dialog?.close()}>
					Cancel
				</button>
			</div>
		</form>
	</dialog>
{/if}
