import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render } from '@testing-library/svelte';
import Pagination from '../src/shared/ui/Pagination.svelte';
import { pageItems } from '../src/shared/ui/pagination';
import { formatRemaining } from '../src/shared/format/duration';

afterEach(cleanup);

describe('pageItems', () => {
	it('lists every page when they fit', () => {
		expect(pageItems(1, 1)).toEqual([1]);
		expect(pageItems(3, 7)).toEqual([1, 2, 3, 4, 5, 6, 7]);
	});
	it('keeps the first and last page and puts a gap for hidden runs', () => {
		expect(pageItems(1, 569)).toEqual([1, 2, 3, 4, 5, 'gap-end', 569]);
		expect(pageItems(4, 569)).toEqual([1, 2, 3, 4, 5, 'gap-end', 569]);
		expect(pageItems(5, 569)).toEqual([1, 'gap-start', 4, 5, 6, 'gap-end', 569]);
		expect(pageItems(300, 569)).toEqual([1, 'gap-start', 299, 300, 301, 'gap-end', 569]);
		expect(pageItems(565, 569)).toEqual([1, 'gap-start', 564, 565, 566, 'gap-end', 569]);
		expect(pageItems(569, 569)).toEqual([1, 'gap-start', 565, 566, 567, 568, 569]);
	});
	it('never hides a single page behind a gap, and keeps the same length', () => {
		for (let page = 1; page <= 40; page++) {
			const items = pageItems(page, 40);
			expect(items).toHaveLength(7);
			for (let i = 1; i < items.length; i++) {
				const [a, b] = [items[i - 1], items[i]];
				if (typeof a === 'number' && typeof b === 'number') expect(b).toBe(a + 1);
			}
			expect(items).toContain(page);
		}
	});
	it('clamps a page outside the range', () => {
		expect(pageItems(0, 3)).toEqual([1, 2, 3]);
		expect(pageItems(99, 10)).toEqual([1, 'gap-start', 6, 7, 8, 9, 10]);
	});
});

describe('Pagination', () => {
	it('offers first, last, numbered pages and a page field', async () => {
		const onpage = vi.fn();
		const { container, getByRole, getByLabelText } = render(Pagination, {
			props: { page: 6, pageSize: 25, total: 14_218, onpage, onpagesize: vi.fn() },
		});
		expect(container.textContent).toContain('126–150 of 14,218');
		expect(getByRole('button', { name: 'Page 6' }).getAttribute('aria-current')).toBe('page');
		expect(container.querySelectorAll('.gap')).toHaveLength(2);
		await fireEvent.click(getByRole('button', { name: 'Last page' }));
		expect(onpage).toHaveBeenLastCalledWith(569);
		await fireEvent.click(getByRole('button', { name: 'First page' }));
		expect(onpage).toHaveBeenLastCalledWith(1);
		await fireEvent.click(getByRole('button', { name: 'Page 7' }));
		expect(onpage).toHaveBeenLastCalledWith(7);
		const field = getByLabelText('Go to page') as HTMLInputElement;
		await fireEvent.input(field, { target: { value: '9999' } });
		await fireEvent.submit(field.form!);
		expect(onpage).toHaveBeenLastCalledWith(569);
	});
	it('disables first and previous on the first page, next and last on the last', () => {
		const { getByRole } = render(Pagination, {
			props: { page: 3, pageSize: 25, total: 60, onpage: vi.fn(), onpagesize: vi.fn() },
		});
		expect((getByRole('button', { name: 'First page' }) as HTMLButtonElement).disabled).toBe(false);
		expect((getByRole('button', { name: 'Next page' }) as HTMLButtonElement).disabled).toBe(true);
		expect((getByRole('button', { name: 'Last page' }) as HTMLButtonElement).disabled).toBe(true);
	});
	it('shows only previous and next when the total is unknown', () => {
		const { queryByRole, container } = render(Pagination, {
			props: { page: 2, pageSize: 25, total: 0, hasNext: true, onpage: vi.fn(), onpagesize: vi.fn() },
		});
		expect(queryByRole('button', { name: 'Last page' })).toBeNull();
		expect(container.querySelector('.pages')).toBeNull();
		expect(container.textContent).toContain('Page 2');
	});
});

describe('formatRemaining', () => {
	it('says a time left with its two largest units', () => {
		expect(formatRemaining(166 * 3600 + 17 * 60 + 4)).toBe('6 d 22 h');
		expect(formatRemaining(48 * 3600)).toBe('2 d');
		expect(formatRemaining(3 * 3600 + 5 * 60 + 9)).toBe('3 h 5 min');
		expect(formatRemaining(3600)).toBe('1 h');
		expect(formatRemaining(252)).toBe('4 min 12 s');
		expect(formatRemaining(12)).toBe('12 s');
		expect(formatRemaining(-1)).toBe('');
	});
});
