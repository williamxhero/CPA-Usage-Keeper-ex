// @vitest-environment happy-dom
/* fork-requirement: KEEPER-11 */

import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import App from '@/App';
import i18n from '@/i18n';
import type { RankingLeaderboardResponse } from '@/features/ranking/types';

// Published /auth/session response: the flag is at the root, not inside api_key.
const viewerSession = {
  authenticated: true,
  role: 'api_key_viewer',
  api_key: { id: '42', display_key: 'sk-*********123456', alias: 'Fixture Viewer' },
  oidc_login_enabled: false,
};

const fixtureBoard = (participantID: string, name: string): RankingLeaderboardResponse => ({
  period: 'today',
  metric: 'overall',
  period_key: '2026-10-09',
  generated_at: '2026-10-09T12:00:00Z',
  stale: false,
  entries: [{ rank: 1, participant_id: participantID, display_name: name, avatar_id: 1, value: 11 }],
});

describe('Keeper ranking availability', () => {
  afterEach(() => vi.unstubAllGlobals());

  // Keep the real App, session client, ranking route and page. Replace only HTTP.
  const withViewer = async (session: object, verify: (container: HTMLElement, requested: URL[]) => Promise<void> | void) => {
    const previousLanguage = i18n.language;
    const previousURL = window.location.href;
    const previousAct = globalThis.IS_REACT_ACT_ENVIRONMENT;
    const container = document.createElement('div');
    document.body.appendChild(container);
    const root = createRoot(container);
    globalThis.IS_REACT_ACT_ENVIRONMENT = true;

    const requested: URL[] = [];
    vi.stubGlobal('fetch', async (input: RequestInfo | URL) => {
      const url = new URL(String(input), window.location.href);
      requested.push(url);
      switch (url.pathname) {
        case '/api/v1/auth/session':
          return Response.json(session);
        case '/api/v1/key-ranking/leaderboards':
          return Response.json(fixtureBoard('community-entry', 'Fixture Community'));
        case '/api/v1/key-ranking/local/leaderboards':
          return Response.json(fixtureBoard('42', 'Fixture Local'));
        case '/api/v1/version':
          return Response.json({ version: '2.1.1+1.0.0' });
        default:
          return Response.json({ error: 'No fixture for this request' }, { status: 404 });
      }
    });
    try {
      await i18n.changeLanguage('en');
      window.history.replaceState(null, '', '/key-ranking');
      await act(async () => root.render(<App />));
      await verify(container, requested);
    } finally {
      await act(async () => root.unmount());
      container.remove();
      window.history.replaceState(null, '', previousURL);
      await i18n.changeLanguage(previousLanguage);
      globalThis.IS_REACT_ACT_ENVIRONMENT = previousAct;
    }
  };

  const localControl = (container: HTMLElement) => Array.from(container.querySelectorAll('button'))
    .find((button) => button.textContent === 'Local');
  const localPath = '/api/v1/key-ranking/local/leaderboards';

  it('renders the viewer route and switches to the permitted local leaderboard', async () => {
    await withViewer({ ...viewerSession, local_ranking_enabled: true }, async (container, requested) => {
      const ranking = container.querySelector('[aria-label="Keeper Ranking"]');
      expect(ranking, 'The real viewer route must render a ranking region').not.toBeNull();
      expect(window.location.pathname).toBe('/key-ranking');
      expect(container.querySelector('a[href="/key-ranking"][role="tab"][aria-selected="true"]'), 'Viewer navigation must retain the ranking tab').not.toBeNull();
      expect(container.textContent).toContain('sk-*********123456');
      expect(ranking!.textContent).toContain('Fixture Community');
      expect(requested.some((url) => url.pathname === localPath)).toBe(false);
      const local = localControl(container);
      expect(local, 'The permitted viewer must have a Local scope control').toBeDefined();
      await act(async () => local!.click());
      expect(local!.getAttribute('aria-pressed')).toBe('true');
      expect(ranking!.textContent).toContain('Fixture Local');
      expect(ranking!.textContent).not.toContain('Fixture Community');
      expect(ranking!.querySelector('[data-ranking-local-profile-edit]')).toBeNull();
      expect(requested.some((url) => url.pathname === localPath && url.search === '?period=today&metric=overall')).toBe(true);
    });
  });

  it('keeps local ranking off when the session does not grant it', async () => {
    const legacyKey = { ...viewerSession.api_key, local_ranking_enabled: true };
    for (const session of [viewerSession, { ...viewerSession, local_ranking_enabled: false },
      { ...viewerSession, local_ranking_enabled: false, api_key: legacyKey }]) {
      await withViewer(session, (container, requested) => {
        expect(container.querySelector('[aria-label="Keeper Ranking"]')?.textContent).toContain('Fixture Community');
        expect(localControl(container)).toBeUndefined();
        expect(requested.some((url) => url.pathname === localPath)).toBe(false);
      });
    }
  });

  it('honors the legacy nested flag only when the root flag is absent', async () => {
    const legacyKey = { ...viewerSession.api_key, local_ranking_enabled: true };
    await withViewer({ ...viewerSession, api_key: legacyKey }, (container) => {
      expect(localControl(container)).toBeDefined();
    });
  });
});
