<script lang="ts">
	import type { Snippet } from 'svelte';
	import { ChevronsLeft, ChevronLeft, ChevronRight, ChevronsRight } from '@lucide/svelte';
	import SelectMenu from './SelectMenu.svelte';
	import { t } from '../localization/i18n';
	import { pageItems } from './pagination';

	/**
	 * Bounded pagination: 25/50/100 page sizes, a truthful range, first / previous /
	 * numbered pages (with "…" gaps) / next / last, and a page field for long lists.
	 * The layout follows the width of the table, not of the screen: the size control
	 * and the buttons always share one line; narrow tables show a page field in place
	 * of the numbered pages and put the range on its own line. When the total is
	 * unknown (hasNext), only previous and next are shown.
	 */
	let {
		page,
		pageSize,
		total,
		onpage,
		onpagesize,
		pageSizeControl,
		hasNext,
		resultCount,
	}: {
		page: number;
		pageSize: number;
		total: number;
		onpage: (page: number) => void;
		onpagesize: (size: number) => void;
		hasNext?: boolean;
		resultCount?: number;
		pageSizeControl?: Snippet<[id: string, value: number, setValue: (size: number) => void]>;
	} = $props();

	const id = $props.id();
	const sizes = [25, 50, 100];
	const known = $derived(hasNext === undefined);
	const pageCount = $derived(Math.max(1, Math.ceil(total / pageSize)));
	const from = $derived(total === 0 ? 0 : (page - 1) * pageSize + 1);
	const to = $derived(Math.min(total, page * pageSize));
	const items = $derived(pageItems(page, pageCount));
	const number = new Intl.NumberFormat();
	const fmt = (n: number) => number.format(n);

	let draft = $state('');
	$effect(() => {
		draft = String(page);
	});
	function go(target: number) {
		const next = Math.min(Math.max(1, Math.floor(target)), pageCount);
		if (Number.isFinite(next) && next !== page) onpage(next);
		else draft = String(page);
	}
</script>

<div class="pagination-host">
	<nav class="pagination" aria-label={t('table.pagination')}>
		<div class="size">
			<label for="{id}-size">{t('table.itemsPerPage')}</label>
			{#if pageSizeControl}
				{@render pageSizeControl(`${id}-size`, pageSize, onpagesize)}
			{:else}
				<SelectMenu
					id="{id}-size"
					value={String(pageSize)}
					options={sizes.map((size) => ({ value: String(size), label: String(size) }))}
					onchange={(value) => onpagesize(Number(value))}
				/>
			{/if}
		</div>
		<span class="range numeric" aria-live="polite">
			{known
				? t('table.showing', { from: fmt(from), to: fmt(to), total: fmt(total) })
				: t('table.pageResults', { page, count: resultCount ?? pageSize })}
		</span>
		<div class="buttons">
			{#if known}
				<button
					type="button"
					class="btn-secondary nav edge"
					aria-label={t('table.first')}
					title={t('table.first')}
					disabled={page <= 1}
					onclick={() => go(1)}
				>
					<ChevronsLeft size={16} aria-hidden="true" />
				</button>
			{/if}
			<button
				type="button"
				class="btn-secondary nav"
				aria-label={t('table.previous')}
				title={t('table.previous')}
				disabled={page <= 1}
				onclick={() => onpage(page - 1)}
			>
				<ChevronLeft size={16} aria-hidden="true" />
			</button>
			{#if known}
				<ol class="pages">
					{#each items as item (item)}
						<li>
							{#if typeof item === 'number'}
								<button
									type="button"
									class="page numeric"
									class:current={item === page}
									aria-current={item === page ? 'page' : undefined}
									aria-label={t('table.goToPage', { page: fmt(item) })}
									onclick={() => go(item)}
								>
									{fmt(item)}
								</button>
							{:else}<span class="gap" aria-hidden="true">…</span>{/if}
						</li>
					{/each}
				</ol>
				<form
					class="jump"
					class:always={pageCount > 7}
					onsubmit={(e) => {
						e.preventDefault();
						go(Number(draft));
					}}
				>
					<label class="sr-only" for="{id}-page">{t('table.pageField')}</label>
					<input
						id="{id}-page"
						class="numeric"
						type="number"
						inputmode="numeric"
						min="1"
						max={pageCount}
						bind:value={draft}
						onblur={() => (draft === String(page) ? undefined : go(Number(draft)))}
					/>
					<span class="of numeric">{t('table.ofPages', { count: fmt(pageCount) })}</span>
				</form>
			{:else}
				<span class="page-indicator numeric">{t('table.pageNumber', { page })}</span>
			{/if}
			<button
				type="button"
				class="btn-secondary nav"
				aria-label={t('table.next')}
				title={t('table.next')}
				disabled={known ? page >= pageCount : !hasNext}
				onclick={() => onpage(page + 1)}
			>
				<ChevronRight size={16} aria-hidden="true" />
			</button>
			{#if known}
				<button
					type="button"
					class="btn-secondary nav edge"
					aria-label={t('table.last')}
					title={t('table.last')}
					disabled={page >= pageCount}
					onclick={() => go(pageCount)}
				>
					<ChevronsRight size={16} aria-hidden="true" />
				</button>
			{/if}
		</div>
	</nav>
</div>

<style>
	.pagination-host {
		container-type: inline-size;
		border-top: 1px solid var(--border);
	}
	.pagination {
		--page-h: 36px;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px 16px;
		padding: 12px 16px;
		font-size: 13px;
	}
	.size {
		order: 1;
		display: inline-flex;
		align-items: center;
		gap: 8px;
		color: var(--text-muted);
	}
	.size label {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip: rect(0 0 0 0);
		white-space: nowrap;
	}
	.size :global(.select-menu) {
		width: 76px;
		--control-h: var(--page-h);
	}
	.size :global(.select-menu > button) {
		padding-block: 4px;
		font-size: 13px;
		line-height: 20px;
	}
	.range {
		order: 3;
		width: 100%;
		color: var(--text-muted);
	}
	.buttons {
		order: 2;
		display: flex;
		flex-wrap: nowrap;
		align-items: center;
		gap: 4px;
		margin-left: auto;
		min-width: 0;
	}
	.nav,
	.page {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		min-width: var(--page-h);
		height: var(--page-h);
		min-height: var(--page-h);
		padding: 0 6px;
		font-size: 13px;
	}
	.pages {
		display: none;
		align-items: center;
		gap: 4px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.page {
		border: 1px solid transparent;
		border-radius: var(--radius-control);
		background: transparent;
		color: var(--text);
		cursor: pointer;
	}
	.page:hover {
		background: var(--surface-muted);
	}
	.page:focus-visible {
		outline: 2px solid var(--focus-ring);
		outline-offset: 2px;
	}
	.page.current {
		border-color: var(--accent);
		background: var(--accent-soft);
		color: var(--accent-strong);
		font-weight: 600;
	}
	.gap {
		display: inline-flex;
		justify-content: center;
		min-width: 20px;
		color: var(--text-muted);
	}
	.jump {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		margin: 0 4px;
		color: var(--text-muted);
	}
	.jump input {
		width: 3.6em;
		height: var(--page-h);
		min-height: var(--page-h);
		padding: 0 6px;
		font-size: 13px;
		text-align: center;
		-moz-appearance: textfield;
		appearance: textfield;
	}
	.jump input::-webkit-outer-spin-button,
	.jump input::-webkit-inner-spin-button {
		-webkit-appearance: none;
		margin: 0;
	}
	.of {
		display: none;
		white-space: nowrap;
	}
	.page-indicator {
		color: var(--text-muted);
		min-width: 48px;
		text-align: center;
	}
	/* Very narrow: the page field already reaches the first and last page. */
	@container (max-width: 339px) {
		.edge {
			display: none;
		}
	}
	@container (min-width: 420px) {
		.of {
			display: inline;
		}
	}
	/* Room for the numbered pages: they replace the page field. */
	@container (min-width: 560px) {
		.pages {
			display: inline-flex;
		}
		.jump {
			display: none;
		}
	}
	@container (min-width: 720px) {
		.size label {
			position: static;
			width: auto;
			height: auto;
			overflow: visible;
			clip: auto;
		}
	}
	/* Wide tables: one line, with the range between the size and the buttons. */
	@container (min-width: 900px) {
		.range {
			order: 2;
			width: auto;
		}
		.buttons {
			order: 3;
		}
	}
	/* Long lists also get the page field, so any page is one step away. */
	@container (min-width: 960px) {
		.jump.always {
			display: inline-flex;
		}
	}
</style>
