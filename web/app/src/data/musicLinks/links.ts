import { hrefFor } from '@/components/music/links';
import type { ResolvedMusicLink } from './resolver';

const YOUTUBE_HOSTS = new Set(['music.youtube.com', 'www.youtube.com', 'youtube.com', 'm.youtube.com', 'youtu.be']);
const MUSIC_HOSTS = new Set(['open.spotify.com', 'music.apple.com', ...YOUTUBE_HOSTS]);
const RESOLVER_ORIGIN = 'https://bitchord.in';
export const MAX_LINK_BYTES = 2048;

function parseUrl(value: string): URL | null {
  if (!/^https?:\/\//i.test(value) || /[\u0000-\u001f\u007f\\]/.test(value) || new TextEncoder().encode(value).length > MAX_LINK_BYTES) return null;
  try {
    const url = new URL(value);
    return url.username || url.password || url.port ? null : url;
  } catch {
    return null;
  }
}

export function readResolverUrl(value: string): URLSearchParams | null {
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    return null;
  }
  const origin = typeof location === 'undefined' ? '' : location.origin;
  if ((url.origin !== RESOLVER_ORIGIN && url.origin !== origin) || url.username || url.password || url.pathname !== '/resolve') {
    return null;
  }
  return url.searchParams;
}

/** Pasting a link into ordinary search can reuse the resolver's entry point. */
export function musicResolverHref(value: string): string | null {
  const input = value.trim();
  const owned = readResolverUrl(input);
  if (owned?.has('url')) return `/resolve?${owned}`;
  const url = parseUrl(input);
  return url && MUSIC_HOSTS.has(url.hostname) ? `/resolve?${new URLSearchParams({ url: input })}` : null;
}

export function musicSearchHref(query: string): string {
  return query ? `/search?${new URLSearchParams({ q: query })}` : '/search';
}

/** Keep native YouTube links usable if the metadata server is unreachable. */
export function nativeYouTubeLink(input: string): ResolvedMusicLink | null {
  const url = parseUrl(input);
  if (!url || !YOUTUBE_HOSTS.has(url.hostname)) return null;
  const path = url.pathname.replace(/\/$/, '');
  if (/%2f|%5c/i.test(path)) return null;
  const videoIds = url.searchParams.getAll('v');
  if (path === '/watch' && videoIds.length > 1) return null;
  const videoId = url.hostname === 'youtu.be' ? path.slice(1)
    : path === '/watch' ? videoIds[0]
      : path.match(/^\/(?:shorts|embed|v)\/([\w-]+)$/)?.[1];
  const partial = {
    provider: 'youtube_music',
    status: 'partial',
    query: '',
  } as const;
  if (videoId) {
    return /^[\w-]{11}$/.test(videoId)
      ? { ...partial, kind: 'track', id: videoId, canonicalUrl: `https://music.youtube.com/watch?v=${videoId}` }
      : null;
  }
  if (url.hostname === 'youtu.be') return null;
  const lists = url.searchParams.getAll('list');
  const list = path === '/playlist' || path === '/watch' ? (lists.length === 1 ? lists[0] : null)
    : path.match(/^\/browse\/(VL[\w-]+)$/)?.[1];
  const listId = list?.replace(/^VL/, '');
  if (listId && /^[\w-]{2,128}$/.test(listId)) {
    const kind = listId.startsWith('OLAK5uy_') ? 'album' : 'playlist';
    return { ...partial, kind, id: listId, browseId: `VL${listId}`, canonicalUrl: `https://music.youtube.com/playlist?list=${listId}` };
  }
  const browseId = path.match(/^\/browse\/(MPRE[\w-]{1,124})$/)?.[1]
    ?? path.match(/^\/(?:browse|channel)\/(UC[\w-]{1,126})$/)?.[1];
  if (browseId) {
    const kind = browseId.startsWith('MPRE') ? 'album' : 'artist';
    const page = kind === 'album' ? 'browse' : 'channel';
    return { ...partial, kind, id: browseId, browseId, canonicalUrl: `https://music.youtube.com/${page}/${browseId}` };
  }
  const searchValues = path === '/search' ? url.searchParams.getAll('q') : path === '/results' ? url.searchParams.getAll('search_query') : [];
  const query = searchValues.length === 1 ? searchValues[0]?.trim().replace(/\s+/g, ' ') : null;
  if (query && new TextEncoder().encode(query).length <= 512 && !/[\u0000-\u001f\u007f]/.test(query)) {
    return { ...partial, kind: 'search', id: query, query, canonicalUrl: `https://music.youtube.com/search?${new URLSearchParams({ q: query })}` };
  }
  return null;
}

export function nativeMusicDestination(link: ResolvedMusicLink): string | null {
  if (link.provider !== 'youtube_music' || link.kind === 'track') return null;
  if (link.kind === 'search') return musicSearchHref(link.query || link.id);
  const id = link.browseId || link.id;
  const kind = link.kind === 'album' && id.startsWith('VL') ? 'playlist' : link.kind;
  return hrefFor({ kind, id });
}

export function hasNativeTrackId(link: ResolvedMusicLink): boolean {
  return link.provider === 'youtube_music' && link.kind === 'track';
}
