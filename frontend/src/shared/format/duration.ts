import { t } from '../localization/i18n';

/**
 * A time left as the two largest units, the way a person says it:
 * "6 d 22 h", "3 h 5 min", "4 min 12 s", "12 s". A zero second unit is left out
 * ("2 d", "1 h"). Returns "" for a negative or unknown value.
 */
export function formatRemaining(seconds: number): string {
	if (!Number.isFinite(seconds) || seconds < 0) return '';
	const s = Math.floor(seconds);
	const d = Math.floor(s / 86_400),
		h = Math.floor((s % 86_400) / 3_600),
		m = Math.floor((s % 3_600) / 60),
		sec = s % 60;
	if (d > 0) return h ? t('duration.dh', { d, h }) : t('duration.d', { d });
	if (h > 0) return m ? t('duration.hm', { h, m }) : t('duration.h', { h });
	if (m > 0) return sec ? t('duration.ms', { m, s: sec }) : t('duration.m', { m });
	return t('duration.s', { s: sec });
}
