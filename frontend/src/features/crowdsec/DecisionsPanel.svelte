<script lang="ts">
	import { onDestroy, untrack } from 'svelte';
	import { Clock3 } from '@lucide/svelte';
	import DataTable from '../../shared/ui/DataTable.svelte';
	import Button from '../../shared/ui/Button.svelte';
	import Notice from '../../shared/ui/Notice.svelte';
	import ConfirmDialog from '../../shared/ui/ConfirmDialog.svelte';
	import StatusBadge from '../../shared/ui/StatusBadge.svelte';
	import ValueTooltip from '../../shared/ui/ValueTooltip.svelte';
	import { errorMessage } from '../../shared/api/errorMessage';
	import { formatRemaining } from '../../shared/format/duration';
	import { t } from '../../shared/localization/i18n';
	import { prefs } from '../../shared/preferences/preferences.svelte';
	import { fullDate } from '../../shared/ui/relativeTime';
	import type { SortState } from '../../shared/ui/tableTypes';
	import { deleteDecision, listDecisionsPage } from './api';
	import type { CrowdSecDecisionPage, CrowdSecFacetCount, CrowdSecPagedDecision, DecisionSort } from './models';

	/**
	 * Decisions are paged, filtered and sorted on the server: a blocklist alone can
	 * hold tens of thousands of entries, and the browser only ever receives one page.
	 */
	let {
		onadd,
		reloadKey = 0,
		canAdd = true,
		canDelete = true,
	}: { onadd: () => void; reloadKey?: number; canAdd?: boolean; canDelete?: boolean } = $props();
	const c = (key: string, args?: Record<string, string | number>) => t('crowdsecV2.' + key, args);
	const SEARCH_DELAY_MS = 300;

	let data = $state<CrowdSecDecisionPage | null>(null);
	let receivedAt = $state(0);
	let loading = $state(true);
	let error = $state('');
	let actionError = $state('');
	let searchText = $state('');
	let search = $state('');
	let filterValues = $state<Record<string, string>>({ type: '', origin: '', scope: '', scenario: '' });
	let page = $state(1);
	let pageSize = $state(25);
	let sort = $state<SortState>({ column: 'remaining', direction: 'desc' });
	let pending = $state<CrowdSecPagedDecision | null>(null);
	let removing = $state(false);
	let disposed = false;
	let controller = new AbortController();
	let generation = 0;
	let searchTimer: ReturnType<typeof setTimeout> | undefined;
	const number = new Intl.NumberFormat();
	const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

	const columns = $derived([
		{ id: 'value', label: c('decisions.value'), sortable: true, width: 'clamp(150px, 18vw, 240px)' },
		{ id: 'type', label: c('decisions.type'), sortable: true, width: '100px' },
		{ id: 'origin', label: c('decisions.origin'), sortable: true, width: '130px' },
		{ id: 'scenario', label: c('decisions.scenario'), sortable: true, width: 'clamp(160px, 22vw, 320px)' },
		{ id: 'remaining', label: c('decisions.remaining'), sortable: true, width: '140px' },
		{ id: 'actions', label: '', hideLabel: true, width: '120px' },
	]);
	const facetOptions = (facets: CrowdSecFacetCount[] | undefined) => [
		{ value: '', label: t('resolverUI.all') },
		...(facets ?? []).map((f) => ({ value: f.value, label: `${f.value} (${number.format(f.count)})` })),
	];
	const filters = $derived([
		{ id: 'type', label: c('decisions.type'), options: facetOptions(data?.facets.types) },
		{ id: 'origin', label: c('decisions.origin'), options: facetOptions(data?.facets.origins) },
		{ id: 'scope', label: c('decisions.scope'), options: facetOptions(data?.facets.scopes) },
		{ id: 'scenario', label: c('decisions.scenario'), options: facetOptions(data?.facets.scenarios) },
	]);
	const filtered = $derived(
		!!(search || filterValues.type || filterValues.origin || filterValues.scope || filterValues.scenario),
	);

	async function load(refresh = false) {
		const own = ++generation;
		controller.abort();
		controller = new AbortController();
		loading = true;
		error = '';
		try {
			const result = await listDecisionsPage(
				{
					limit: pageSize,
					offset: (page - 1) * pageSize,
					q: search,
					type: filterValues.type,
					origin: filterValues.origin,
					scope: filterValues.scope,
					scenario: filterValues.scenario,
					sort: (sort.direction === 'none' ? '' : sort.column) as DecisionSort,
					order: sort.direction === 'desc' ? 'desc' : 'asc',
					refresh,
				},
				controller.signal,
			);
			if (disposed || own !== generation) return;
			// A removal can leave the current page past the end: go to the last one.
			const lastPage = Math.max(1, Math.ceil(result.total / pageSize));
			if (page > lastPage) {
				page = lastPage;
				return;
			}
			data = result;
			receivedAt = Date.now();
		} catch (e) {
			if (disposed || own !== generation) return;
			if (e instanceof DOMException && e.name === 'AbortError') return;
			error = errorMessage(e, c('decisions.loadFailed'));
		} finally {
			if (!disposed && own === generation) loading = false;
		}
	}

	// Every change of page, size, sort, search or filter reads the matching page.
	$effect(() => {
		void [
			page,
			pageSize,
			sort.column,
			sort.direction,
			search,
			filterValues.type,
			filterValues.origin,
			filterValues.scope,
			filterValues.scenario,
		];
		untrack(() => void load());
	});
	$effect(() => {
		if (reloadKey > 0) untrack(() => void load(true));
	});
	onDestroy(() => {
		disposed = true;
		controller.abort();
		clearTimeout(searchTimer);
	});

	function onsearch(value: string) {
		searchText = value;
		clearTimeout(searchTimer);
		searchTimer = setTimeout(() => {
			search = value.trim();
			page = 1;
		}, SEARCH_DELAY_MS);
	}
	function clearFilters() {
		clearTimeout(searchTimer);
		searchText = '';
		search = '';
		filterValues = { type: '', origin: '', scope: '', scenario: '' };
		page = 1;
	}
	function expiresAt(row: CrowdSecPagedDecision) {
		return fullDate(new Date(receivedAt + row.remaining_seconds * 1000).toISOString(), prefs.language);
	}

	async function confirmRemove() {
		const target = pending;
		if (!target || removing) return;
		removing = true;
		actionError = '';
		try {
			await deleteDecision(target.id);
			pending = null;
			await load(true);
		} catch (e) {
			pending = null;
			actionError = errorMessage(e, c('decisions.removeFailed'));
		} finally {
			removing = false;
		}
	}
</script>

{#if error && data}<div class="notice">
		<Notice tone="error" message={error}><Button size="sm" onclick={() => load()}>{t('common.retry')}</Button></Notice>
	</div>{/if}
{#if actionError}<div class="notice">
		<Notice tone="error" message={actionError} dismissible onDismiss={() => (actionError = '')} />
	</div>{/if}
{#if data}
	<p class="summary numeric">
		{c('decisions.summary', { all: number.format(data.all), time: dateTime.format(new Date(data.fetched_at)) })}
	</p>
{/if}

<div class="decisions" class:busy={loading && !!data} aria-busy={loading}>
	<DataTable
		{columns}
		rows={data?.items ?? []}
		getRowId={(r: CrowdSecPagedDecision) => String(r.id) + ':' + r.value}
		searchValue={searchText}
		{onsearch}
		searchPlaceholder={c('decisions.search')}
		{filters}
		{filterValues}
		onfilterchange={(id: string, v: string) => {
			filterValues = { ...filterValues, [id]: v };
			page = 1;
		}}
		{sort}
		onsort={(column: string) => {
			sort = { column, direction: sort.column === column && sort.direction === 'asc' ? 'desc' : 'asc' };
			page = 1;
		}}
		{page}
		{pageSize}
		total={data?.total ?? 0}
		onpage={(v: number) => (page = v)}
		onpagesize={(v: number) => {
			pageSize = v;
			page = 1;
		}}
		loading={loading && !data}
		error={!!error && !data}
		onretry={() => load()}
		regionLabel={c('section.decisions')}
		minWidth={860}
	>
		{#snippet toolbarActions()}
			<Button onclick={() => load(true)} pending={loading} disabled={loading}>{c('refresh')}</Button>
			{#if canAdd}<Button variant="primary" onclick={onadd}>{c('decisions.add')}</Button>{/if}
		{/snippet}
		{#snippet rowSnippet(row: CrowdSecPagedDecision)}
			<td>
				<ValueTooltip text={row.value} truncate><strong>{row.value}</strong></ValueTooltip><span class="scope">
					{row.scope}
				</span>
			</td>
			<td><StatusBadge size="sm" tone={row.type === 'ban' ? 'danger' : 'neutral'} text={row.type || '—'} /></td>
			<td>{row.origin || '—'}</td>
			<td><ValueTooltip text={row.scenario} truncate>{row.scenario || '—'}</ValueTooltip></td>
			<td class="numeric">
				{#if row.remaining_seconds >= 0}<ValueTooltip
						text={c('decisions.expiresAt', { time: expiresAt(row) })}
						timestamp
					>
						<Clock3 size={14} aria-hidden="true" />{formatRemaining(row.remaining_seconds)}
					</ValueTooltip>{:else}{row.duration || '—'}{/if}
			</td>
			<td>
				{#if canDelete}<Button size="sm" variant="danger" onclick={() => (pending = row)}>
						{c('decisions.remove')}
					</Button>{:else}—{/if}
			</td>
		{/snippet}
		{#snippet emptyState()}
			<h2>{c(filtered ? 'decisions.noMatches' : 'decisions.empty')}</h2>
			<p>{c(filtered ? 'decisions.adjust' : 'decisions.emptyHelp')}</p>
			{#if filtered}<Button onclick={clearFilters}>{c('decisions.clear')}</Button>{:else if canAdd}<Button
					onclick={onadd}
				>
					{c('decisions.add')}
				</Button>{/if}
		{/snippet}
	</DataTable>
</div>

<ConfirmDialog
	open={!!pending}
	danger
	title={c('decisions.removeTitle')}
	message={pending ? c('decisions.removeMessage', { value: pending.value }) : ''}
	cancelLabel={t('common.cancel')}
	confirmLabel={c('decisions.removeConfirm')}
	oncancel={() => {
		if (!removing) pending = null;
	}}
	onconfirm={confirmRemove}
/>

<style>
	.notice {
		margin-bottom: 16px;
	}
	.summary {
		margin: 0 0 12px;
		font-size: 14px;
		color: var(--text-muted);
	}
	.decisions {
		transition: opacity 120ms ease;
	}
	.decisions.busy {
		opacity: 0.6;
	}
	.scope {
		display: block;
		color: var(--text-muted);
		font-size: 12px;
	}
</style>
