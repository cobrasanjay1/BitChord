import type { RequestContext } from './dnr';

export function isMusicResolverRequest(
  request: RequestContext,
  appOrigin: string,
  resolverOrigin: string | null,
): boolean {
  if (!resolverOrigin || !request.appContents || request.initiatorOrigin !== appOrigin) return false;
  if (request.method !== 'POST' && request.method !== 'OPTIONS') return false;
  try {
    const url = new URL(request.url);
    return (
      (url.protocol === 'https:' || url.protocol === 'http:') &&
      url.origin === resolverOrigin &&
      (url.pathname === '/api/resolve' || url.pathname === '/api/resolve/match')
    );
  } catch {
    return false;
  }
}
