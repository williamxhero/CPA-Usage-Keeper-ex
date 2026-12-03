// @vitest-environment happy-dom
/* fork-requirement: KEEPER-11 */

import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import App from '@/App';
import i18n from '@/i18n';

// Keep the real App, session client, ranking route and page. Replace only HTTP.
const fixtureBoard = (name: string) => ({
  period: 'today',
  metric: 'overall',
  period_key: '2026-10-09',
  generated_at: '2026-10-09T12:00:00Z',
  entries: [{ rank: 1, participant_id: 'fixture-entry', display_name: name, avatar_id: 1, score: 1 }],
});

describe('Keeper ranking availability', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('renders the viewer route and switches to the permitted local leaderboard', async () => {
    const previousLanguage = i18n.language;
    const previousURL = window.location.href;
    const previousAct = globalThis.IS_REACT_ACT_ENVIRONMENT;
    const container = document.createElement('div');
    document.body.appendChild(container);
    const root = createRoot(container);
    globalThis.IS_REACT_ACT_ENVIRONMENT = true;

    const fetch = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input), window.location.href).pathname;
      switch (path) {
        case '/api/v1/auth/session':
          return Response.json({ authenticated: true, role: 'api_key_viewer', api_key: { display_key: 'Fixture key', local_ranking_enabled: true } });
        case '/api/v1/key-ranking/leaderboards':
          return Response.json(fixtureBoard('Fixture Community'));
        case '/api/v1/key-ranking/local/leaderboards':
          return Response.json(fixtureBoard('Fixture Local'));
        case '/api/v1/version':
          return Response.json({ version: '2.1.1+1.0.0' });
        default:
          return Response.json({ error: 'No fixture for this request' }, { status: 404 });
      }
    });
    vi.stubGlobal('fetch', fetch);
    try {
      await i18n.changeLanguage('en');
      window.history.replaceState(null, '', '/key-ranking');
      await act(async () => root.render(<App />));
      const ranking = container.querySelector('[aria-label="Keeper Ranking"]');
      expect(ranking, 'The real viewer route must render a ranking region').not.toBeNull();
      expect(window.location.pathname).toBe('/key-ranking');
      expect(container.querySelector('a[href="/key-ranking"][role="tab"][aria-selected="true"]'), 'Viewer navigation must retain the ranking tab').not.toBeNull();
      expect(ranking!.textContent).toContain('Fixture Community');
      const local = Array.from(container.querySelectorAll('button')).find((button) => button.textContent === 'Local');
      expect(local, 'The permitted viewer must have a Local scope control').toBeDefined();
      await act(async () => local!.click());
      expect(local!.getAttribute('aria-pressed')).toBe('true');
      expect(ranking!.textContent).toContain('Fixture Local');
      expect(ranking!.textContent).not.toContain('Fixture Community');
    } finally {
      await act(async () => root.unmount());
      container.remove();
      window.history.replaceState(null, '', previousURL);
      await i18n.changeLanguage(previousLanguage);
      globalThis.IS_REACT_ACT_ENVIRONMENT = previousAct;
    }
  });
});
