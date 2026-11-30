/** One entry of a page list: a page number, or a gap shown as "…". */
export type PageItem = number | 'gap-start' | 'gap-end';

/**
 * The page numbers to show: always the first and last page, the current page and
 * `siblings` pages on each side, with a gap ("…") for every run of hidden pages.
 * A gap never hides a single page: that page is shown instead, so the list keeps
 * the same length (siblings * 2 + 5) whatever the current page is.
 */
export function pageItems(page: number, count: number, siblings = 1): PageItem[] {
	const total = Math.max(1, Math.floor(count));
	const current = Math.min(Math.max(1, Math.floor(page)), total);
	const slots = siblings * 2 + 5;
	if (total <= slots) return Array.from({ length: total }, (_, i) => i + 1);

	const edge = siblings * 2 + 3; // pages shown next to an edge when the other side has a gap
	if (current <= edge - siblings) {
		return [...Array.from({ length: edge }, (_, i) => i + 1), 'gap-end', total];
	}
	if (current >= total - edge + siblings + 1) {
		return [1, 'gap-start', ...Array.from({ length: edge }, (_, i) => total - edge + i + 1)];
	}
	const middle = Array.from({ length: siblings * 2 + 1 }, (_, i) => current - siblings + i);
	return [1, 'gap-start', ...middle, 'gap-end', total];
}
