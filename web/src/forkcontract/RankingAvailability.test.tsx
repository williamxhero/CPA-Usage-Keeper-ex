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

const sessionPath = '/api/v1/auth/session';
const localPath = '/api/v1/key-ranking/local/leaderboards';
const allowedSession = { ...viewerSession, local_ranking_enabled: true };
type HTTPFixtures = Record<string, (init?: RequestInit) => Response | Promise<Response>>;

describe('Keeper ranking availability', () => {
  afterEach(() => vi.unstubAllGlobals());

  // Keep the real App, session client, ranking route and page. Replace only HTTP.
  const withViewer = async (session: object, verify: (container: HTMLElement, requested: URL[]) => Promise<void> | void, fixtures: HTTPFixtures = {}, path = '/key-ranking') => {
    const previousLanguage = i18n.language;
    const previousURL = window.location.href;
    const previousAct = globalThis.IS_REACT_ACT_ENVIRONMENT;
    const container = document.createElement('div');
    document.body.appendChild(container);
    const root = createRoot(container);
    globalThis.IS_REACT_ACT_ENVIRONMENT = true;

    const requested: URL[] = [];
    vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), window.location.href);
      requested.push(url);
      const fixture = fixtures[url.pathname];
      if (fixture) return fixture(init);
      switch (url.pathname) {
        case sessionPath:
          return Response.json(session);
        case '/api/v1/key-ranking/leaderboards':
          return Response.json(fixtureBoard('community-entry', 'Fixture Community'));
        case localPath:
          return Response.json(fixtureBoard('42', 'Fixture Local'));
        case '/api/v1/version':
          return Response.json({ version: '2.1.1+1.0.0' });
        default:
          return Response.json({ error: 'No fixture for this request' }, { status: 404 });
      }
    });
    try {
      await i18n.changeLanguage('en');
      window.history.replaceState(null, '', path);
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
  const submitAPIKey = async (container: HTMLElement) => {
    const tab = Array.from(container.querySelectorAll<HTMLButtonElement>('[role="tab"]'))
      .find((button) => button.textContent === 'API Key View');
    await act(async () => tab!.click());
    const input = container.querySelector<HTMLInputElement>('input[type="password"]')!;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, 'fixture-key');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => container.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
  };

  it('rejects malformed session authentication and preserves the real login error', async () => {
    const loginPath = '/api/v1/auth/api-key-login';
    await withViewer({ ...allowedSession, authenticated: 'false' }, async (container, requested) => {
      expect(container.querySelector('[data-keeper-page="login"]')).not.toBeNull();
      expect(localControl(container)).toBeUndefined();
      expect(requested.some((url) => url.pathname === localPath)).toBe(false);
      await submitAPIKey(container);
      expect(requested.some((url) => url.pathname === loginPath)).toBe(true);
      expect(container.textContent).toContain('API Key is incorrect');
    }, { [loginPath]: () => Response.json({ error: 'invalid key' }, { status: 401 }) });
  });

  it('does not grant Local after login with malformed session authentication', async () => {
    let signedIn = false;
    await withViewer(viewerSession, async (container, requested) => {
      await submitAPIKey(container);
      expect(signedIn).toBe(true);
      expect(container.textContent).toContain('Unable to open the API Key dashboard right now');
      expect(localControl(container)).toBeUndefined();
      expect(requested.some((url) => url.pathname === localPath)).toBe(false);
    }, {
      '/api/v1/auth/api-key-login': () => { signedIn = true; return new Response(null, { status: 204 }); },
      [sessionPath]: () => Response.json(signedIn ? { ...allowedSession, authenticated: 'true' } : { authenticated: false }),
    });
  });

  it('uses the embed login response instead of treating malformed cookie evidence as authenticated', async () => {
    let loginAccepted = false;
    try {
      await withViewer(viewerSession, async (container) => {
        await submitAPIKey(container);
        expect(loginAccepted).toBe(true);
        expect(container.textContent).toContain('Fixture Community');
        const local = localControl(container);
        expect(local).toBeDefined();
        await act(async () => local!.click());
        expect(container.textContent).toContain('Fixture Local');
      }, {
        '/api/v1/auth/api-key-login': () => {
          loginAccepted = true;
          return Response.json({ session_token: 'fixture-embed-token' });
        },
        [sessionPath]: (init) => {
          const token = new Headers(init?.headers).get('X-CPA-Usage-Keeper-Embed-Session');
          if (token === 'fixture-embed-token') return Response.json(allowedSession);
          return Response.json(loginAccepted ? { ...allowedSession, authenticated: 'true' } : { authenticated: false });
        },
      }, '/key-ranking?embed=cpamc');
    } finally {
      window.sessionStorage.removeItem('cpa_usage_keeper_embed_session');
    }
  });

  const refresh = (container: HTMLElement) => act(async () => {
    container.querySelector<HTMLButtonElement>('[data-dashboard-refresh]')!.click();
  });

  it('hides revoked Local data and ignores a late board until a fresh session grants access', async () => {
    const lateLocal = Promise.withResolvers<Response>();
    const refreshedSession = Promise.withResolvers<Response>();
    let sessionResponse: Response | Promise<Response> = Response.json(allowedSession);
    let localResponse: () => Response | Promise<Response> = () => Response.json(fixtureBoard('42', 'Fixture Local'));

    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
    try {
      await withViewer(allowedSession, async (container, requested) => {
        await act(async () => localControl(container)!.click());
        expect(container.textContent).toContain('Fixture Local');

        // Keep an automatic refresh in flight without clearing the already loaded rows.
        // The HTTP fixture does not honor abort, so the older response can still arrive.
        const localRequests = requested.filter((url) => url.pathname === localPath).length;
        localResponse = () => lateLocal.promise;
        await act(async () => { vi.advanceTimersByTime(60_000); });
        expect(requested.filter((url) => url.pathname === localPath)).toHaveLength(localRequests + 1);
        expect(container.textContent).toContain('Fixture Local');

        sessionResponse = refreshedSession.promise;
        localResponse = () => new Response('404 page not found', { status: 404 });
        await refresh(container);
        expect(container.textContent).not.toContain('Fixture Local');
        expect(localControl(container)).toBeUndefined();
        expect(container.textContent).toContain('Fixture Community');

        await act(async () => lateLocal.resolve(Response.json(fixtureBoard('42', 'Late Local'))));
        expect(localControl(container)).toBeUndefined();
        expect(container.textContent).not.toContain('Late Local');
        expect(container.textContent).toContain('Fixture Community');

        await act(async () => refreshedSession.resolve(Response.json(allowedSession)));
        expect(localControl(container)?.getAttribute('aria-pressed')).toBe('false');
        expect(container.textContent).not.toContain('Fixture Local');
        expect(container.textContent).not.toContain('Late Local');
        localResponse = () => Response.json(fixtureBoard('42', 'Fresh Local'));
        await act(async () => localControl(container)!.click());
        expect(container.textContent).toContain('Fresh Local');
      }, { [sessionPath]: () => sessionResponse, [localPath]: () => localResponse() });
    } finally {
      vi.useRealTimers();
    }
  });

  it('clears stale Local rows on denial and keeps Local off when the refreshed root flag is false', async () => {
    let session: object = allowedSession;
    let localStatus = 200;
    await withViewer(allowedSession, async (container) => {
      await act(async () => localControl(container)!.click());
      expect(container.textContent).toContain('Fixture Local');

      localStatus = 503;
      await refresh(container);
      expect(container.querySelector('[role="alert"]')?.textContent).toContain('Unable to reach the ranking service');
      expect(container.textContent).toContain('Fixture Local');
      expect(localControl(container)?.getAttribute('aria-pressed')).toBe('true');

      session = { ...allowedSession, local_ranking_enabled: false, api_key: { ...viewerSession.api_key, local_ranking_enabled: true } };
      localStatus = 403;
      await refresh(container);
      expect(container.textContent).not.toContain('Fixture Local');
      expect(localControl(container)).toBeUndefined();
      expect(container.textContent).toContain('Fixture Community');
    }, {
      [sessionPath]: () => Response.json(session),
      [localPath]: () => {
        if (localStatus === 200) return Response.json(fixtureBoard('42', 'Fixture Local'));
        return Response.json({ error: localStatus === 403 ? 'forbidden' : 'local_ranking_unavailable' }, { status: localStatus });
      },
    });
  });

  it('requires an exact usable viewer ID to restore Local after denial', async () => {
    const scenarios = [
      ['both IDs absent', undefined, undefined, 'api_key_viewer', false],
      ['current ID absent', undefined, '42', 'api_key_viewer', false],
      ['fresh ID absent', '42', undefined, 'api_key_viewer', false],
      ['null IDs', null, null, 'api_key_viewer', false],
      ['numeric IDs', 42, 42, 'api_key_viewer', false],
      ['empty IDs', '', '', 'api_key_viewer', false],
      ['blank IDs', ' \t', ' \t', 'api_key_viewer', false],
      ['different viewer', '42', '7', 'api_key_viewer', false],
      ['IDs match only after trimming', '42', ' 42 ', 'api_key_viewer', false],
      ['matching ID with wrong role', '42', '42', 'admin', false],
      ['matching usable viewer ID', '42', '42', 'api_key_viewer', true],
    ] as const;

    for (const [label, currentID, freshID, freshRole, canRestore] of scenarios) {
      const current = { ...allowedSession, api_key: { ...viewerSession.api_key, id: currentID } };
      const fresh = { ...allowedSession, role: freshRole, api_key: { id: freshID, display_key: 'sk-*********654321' } };
      const refreshedSession = Promise.withResolvers<Response>();
      let denied = false;

      await withViewer(current, async (container, requested) => {
        // Legacy IDs do not stop an initially granted viewer from selecting Local.
        const local = localControl(container);
        expect(local, label).toBeDefined();
        await act(async () => local!.click());
        expect(container.textContent, label).toContain('Fixture Local');

        denied = true;
        const beforeDenial = requested.length;
        await refresh(container);
        expect(requested.slice(beforeDenial).some((url) => url.pathname === sessionPath), label).toBe(true);
        expect(localControl(container), label).toBeUndefined();
        await act(async () => refreshedSession.resolve(Response.json(fresh)));

        expect(container.textContent, label).toContain('Fixture Community');
        expect(container.textContent, label).toContain(viewerSession.api_key.display_key);
        expect(container.textContent, label).not.toContain('Fixture Local');
        if (canRestore) {
          expect(localControl(container)?.getAttribute('aria-pressed'), label).toBe('false');
        } else {
          expect.soft(localControl(container), label).toBeUndefined();
        }
      }, {
        [sessionPath]: () => denied ? refreshedSession.promise : Response.json(current),
        [localPath]: () => denied ? new Response(null, { status: 403 }) : Response.json(fixtureBoard('42', 'Fixture Local')),
      });
    }
  });

  it('leaves the current viewer on Community when capability refresh returns malformed authentication', async () => {
    let denied = false;
    await withViewer(allowedSession, async (container) => {
      await act(async () => localControl(container)!.click());
      expect(container.textContent).toContain('Fixture Local');
      denied = true;
      await refresh(container);
      expect(container.textContent).toContain('Fixture Community');
      expect(container.textContent).toContain(viewerSession.api_key.display_key);
      expect(container.textContent).not.toContain('Fixture Local');
      expect(localControl(container)).toBeUndefined();
    }, {
      [sessionPath]: () => Response.json(denied ? { ...allowedSession, authenticated: 'true' } : allowedSession),
      [localPath]: () => denied ? new Response(null, { status: 404 }) : Response.json(fixtureBoard('42', 'Fixture Local')),
    });
  });

  it('drops the displayed local board after the server rejects an expired session', async () => {
    let expired = false;
    await withViewer(allowedSession, async (container) => {
      await act(async () => localControl(container)!.click());
      expect(container.textContent).toContain('Fixture Local');
      expired = true;
      await refresh(container);
      expect(container.querySelector('[data-keeper-page="login"]')).not.toBeNull();
      expect(localControl(container)).toBeUndefined();
      expect(container.textContent).not.toContain('Fixture Local');
    }, { [localPath]: () => expired ? Response.json({ error: 'unauthorized' }, { status: 401 }) : Response.json(fixtureBoard('42', 'Fixture Local')) });
  });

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
