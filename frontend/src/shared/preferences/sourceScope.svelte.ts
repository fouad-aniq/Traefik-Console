// Which objects the lists and the map show: all, only the ones the Console manages, or only
// external ones (Docker labels, hand-written files, Traefik's own). One reactive choice shared by
// every page and remembered in this browser, so switching once applies everywhere.
import { loadSourceScope, saveSourceScope, type SourceScope } from './preferences';

export type { SourceScope } from './preferences';

export const sourceScope = $state<{ value: SourceScope }>({ value: loadSourceScope() });

export function setSourceScope(value: SourceScope): void {
	sourceScope.value = value;
	saveSourceScope(value);
}

/** Whether a row with this origin is shown under the current choice. */
export function inSourceScope(origin: string | undefined): boolean {
	return sourceScope.value === 'all' || (origin ?? 'managed') === sourceScope.value;
}

/** How many rows each choice shows, for the toggle's counts. */
export function sourceCounts<T>(rows: readonly T[], originOf: (row: T) => string | undefined) {
	const external = rows.filter((row) => originOf(row) === 'external').length;
	return { all: rows.length, managed: rows.length - external, external };
}
