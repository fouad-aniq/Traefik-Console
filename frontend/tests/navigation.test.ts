import { afterEach, describe, expect, it, vi } from 'vitest';
import { createNavigation } from '../src/shell/navigation';

const here = () => window.location.pathname + window.location.search;

describe('path navigation', () => {
	let stop: (() => void) | undefined;
	afterEach(() => {
		stop?.();
		stop = undefined;
		history.replaceState(null, '', '/');
	});

	it('opens an old #/ address at its path', () => {
		history.replaceState(null, '', '/#/routers/new?domain=a.example');
		const onRoute = vi.fn();
		createNavigation(onRoute);
		expect(here()).toBe('/routers/new?domain=a.example');
		expect(window.location.hash).toBe('');
	});

	it('moves between pages without # and follows console links in place', () => {
		const onRoute = vi.fn();
		const nav = createNavigation(onRoute);
		stop = nav.start();
		nav.navigate('/resolvers');
		expect(here()).toBe('/resolvers');
		expect(onRoute).toHaveBeenLastCalledWith('/resolvers');

		const link = document.createElement('a');
		link.href = '/changes/history/12';
		document.body.append(link);
		const click = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 });
		link.dispatchEvent(click);
		expect(click.defaultPrevented).toBe(true);
		expect(here()).toBe('/changes/history/12');
		expect(onRoute).toHaveBeenLastCalledWith('/changes/history/12');

		// Links outside the app, and new-tab clicks, are left to the browser.
		link.href = '/api/v1/health';
		const api = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 });
		link.dispatchEvent(api);
		expect(api.defaultPrevented).toBe(false);
		link.href = '/routers';
		const newTab = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0, ctrlKey: true });
		link.dispatchEvent(newTab);
		expect(newTab.defaultPrevented).toBe(false);
		link.remove();
	});
});
