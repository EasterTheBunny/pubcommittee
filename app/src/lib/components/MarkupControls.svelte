<script lang="ts">
	import WriteLink from './WriteLink.svelte';

	// Ask for a bill to be marked up, and withdraw the request (M2-19). The request control shows as selected
	// once the person has asked (from their own list with scripts, from the return address without); the
	// withdraw control shows only while there is a request.
	let { id }: { id: string } = $props();
</script>

<WriteLink op="markup-request" params={{ id }} toggle={{ kind: 'markup_request', id }}>
	Ask for markup
</WriteLink>
<WriteLink
	op="markup-withdraw"
	params={{ id }}
	toggle={{ kind: 'markup_request', id, withdraw: true }}
>
	Withdraw my request
</WriteLink>
