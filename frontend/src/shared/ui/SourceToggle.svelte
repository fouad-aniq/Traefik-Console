<script lang="ts">
	/**
	 * All · Managed · External as a small three-position pill that sits at the right end of a
	 * search field. The same control, wording and remembered choice on every list and on the map.
	 * Counts, when given, are in the tooltip and read out with each choice.
	 */
	import { t } from '../localization/i18n';
	import { setSourceScope, sourceScope, type SourceScope } from '../preferences/sourceScope.svelte';

	let { counts }: { counts?: Record<SourceScope, number> } = $props();

	const SCOPES: SourceScope[] = ['all', 'managed', 'external'];
</script>

<div class="source" role="group" aria-label={t('table.source.label')}>
	{#each SCOPES as scope (scope)}
		<button
			type="button"
			aria-pressed={sourceScope.value === scope}
			title={counts ? `${t('table.source.' + scope)}: ${counts[scope]}` : undefined}
			onclick={() => setSourceScope(scope)}
		>
			{t('table.source.' + scope)}{#if counts}<span class="sr-only"> {counts[scope]}</span>{/if}
		</button>
	{/each}
</div>

<style>
	.source {
		display: inline-grid;
		grid-auto-flow: column;
		gap: 2px;
		flex: none;
		height: 28px;
		padding: 2px;
		border: 1px solid var(--border);
		border-radius: 999px;
		background: var(--surface-muted);
	}
	button {
		min-width: 0;
		padding: 0 10px;
		border: 0;
		border-radius: 999px;
		background: transparent;
		color: var(--text-muted);
		font: inherit;
		font-size: 12px;
		line-height: 1;
		white-space: nowrap;
		cursor: pointer;
	}
	button:hover {
		color: var(--text);
	}
	button[aria-pressed='true'] {
		background: var(--accent);
		color: var(--surface);
		font-weight: 600;
	}
	button:focus-visible {
		outline: 2px solid var(--focus-ring);
		outline-offset: 1px;
	}
	@media (max-width: 420px) {
		button {
			padding: 0 7px;
		}
	}
</style>
