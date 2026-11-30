import { navigationGuard } from '../lib/stores/navigationGuard';

const INDEX = 'tcNavigationIndex';

/** The page address: path and query, e.g. `/routers/new?domain=x`. */
export function currentLocation(): string {
	return (window.location.pathname || '/') + window.location.search;
}

/** Old `#/page` addresses (bookmarks from before path routing) open the same page. */
function migrateHash() {
	const hash = window.location.hash;
	if (hash.startsWith('#/')) history.replaceState(history.state, '', hash.slice(1));
}

/** Path routes and browser history. Unsaved-form protection belongs to the shared guard. */
export function createNavigation(onRoute: (path: string) => void) {
	migrateHash();
	let currentPath = currentLocation();
	let currentIndex = 0;
	let restoring: { index: number; delta: number } | null = null;
	let approvedIndex: number | null = null;
	const stateAt = (index: number) => ({ ...history.state, [INDEX]: index });

	function navigate(path: string) {
		if (path === currentPath) return;
		navigationGuard.requestNavigation(() => {
			history.pushState(stateAt(++currentIndex), '', path);
			currentPath = path;
			onRoute(path);
		});
	}

	function changed() {
		migrateHash();
		const path = currentLocation();
		const knownIndex = history.state?.[INDEX];
		if (restoring) {
			if (knownIndex !== currentIndex || path !== currentPath) return;
			const target = restoring;
			restoring = null;
			navigationGuard.requestNavigation(() => {
				approvedIndex = target.index;
				history.go(target.delta);
			});
			return;
		}
		if (path === currentPath && knownIndex === currentIndex) return;
		// Direct edits to the hash create an entry that inherits the old state.
		const targetIndex = typeof knownIndex === 'number' && knownIndex !== currentIndex ? knownIndex : currentIndex + 1;
		if (knownIndex !== targetIndex) history.replaceState(stateAt(targetIndex), '');
		if (approvedIndex === targetIndex || !navigationGuard.isDirty) {
			approvedIndex = null;
			currentIndex = targetIndex;
			currentPath = path;
			onRoute(path);
			return;
		}
		const delta = targetIndex - currentIndex;
		restoring = { index: targetIndex, delta };
		// Restore the cursor, preserving history. Discard replays the traversal once;
		// Keep editing stays at the restored entry without pushing a duplicate.
		history.go(-delta);
	}

	function beforeUnload(event: BeforeUnloadEvent) {
		if (navigationGuard.isDirty) {
			event.preventDefault();
			event.returnValue = '';
		}
	}

	/** Links inside the console (`<a href="/routers">`) change the page without reloading it. */
	function clicked(event: MouseEvent) {
		if (
			event.defaultPrevented ||
			event.button !== 0 ||
			event.metaKey ||
			event.ctrlKey ||
			event.shiftKey ||
			event.altKey
		)
			return;
		const link = (event.target as Element | null)?.closest?.('a');
		if (!link || (link.target && link.target !== '_self') || link.hasAttribute('download')) return;
		const href = link.getAttribute('href') ?? '';
		if (!href.startsWith('/') || href.startsWith('//') || href.startsWith('/api/') || href.startsWith('/assets/'))
			return;
		event.preventDefault();
		navigate(href);
	}

	function start() {
		currentIndex = typeof history.state?.[INDEX] === 'number' ? history.state[INDEX] : 0;
		history.replaceState(stateAt(currentIndex), '');
		window.addEventListener('popstate', changed);
		window.addEventListener('hashchange', changed);
		window.addEventListener('beforeunload', beforeUnload);
		document.addEventListener('click', clicked);
		return () => {
			window.removeEventListener('popstate', changed);
			window.removeEventListener('hashchange', changed);
			window.removeEventListener('beforeunload', beforeUnload);
			document.removeEventListener('click', clicked);
			navigationGuard.cancelDiscard();
		};
	}
	return { navigate, start };
}
