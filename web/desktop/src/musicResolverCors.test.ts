import { describe, expect, it } from 'vitest';
import type { RequestContext } from './dnr';
import { isMusicResolverRequest } from './musicResolverCors';

const appOrigin = 'app://bitchord';
const resolverOrigin = 'https://backend.example';
const fromApp: RequestContext = {
  url: `${resolverOrigin}/api/resolve`,
  method: 'POST',
  resourceType: 'xhr',
  own: false,
  initiator: 'bitchord',
  initiatorOrigin: appOrigin,
  appContents: true,
};

describe('isMusicResolverRequest', () => {
  it.each(['/api/resolve', '/api/resolve/match'])('accepts POST and preflight on %s', (path) => {
    const url = `${resolverOrigin}${path}`;
    expect(isMusicResolverRequest({ ...fromApp, url }, appOrigin, resolverOrigin)).toBe(true);
    expect(isMusicResolverRequest({ ...fromApp, url, method: 'OPTIONS' }, appOrigin, resolverOrigin)).toBe(true);
  });

  it('requires the configured origin, exact route and method, and the app renderer', () => {
    const outsideScope: Partial<RequestContext>[] = [
      { appContents: false },
      { initiatorOrigin: 'https://bitchord' },
      { method: 'GET' },
      { url: 'https://backend.example.attacker.test/api/resolve' },
      { url: 'https://backend.example:444/api/resolve' },
      { url: `${resolverOrigin}/api/resolve/extra` },
    ];
    for (const changes of outsideScope) {
      expect(isMusicResolverRequest({ ...fromApp, ...changes }, appOrigin, resolverOrigin)).toBe(false);
    }
    expect(isMusicResolverRequest(fromApp, appOrigin, null)).toBe(false);
  });
});
