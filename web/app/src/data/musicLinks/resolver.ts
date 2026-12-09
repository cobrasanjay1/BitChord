import { queryOptions } from '@tanstack/react-query';
import { toTrack } from '@/components/music/play';
import { hrefFor } from '@/components/music/links';
import { config } from '@/config';
import { fetchTrackLinks, searchSongs, searchVideos } from '@/data/music/api';
import { searchQuery } from '@/data/music/queries';
import type { MusicItem, Track } from '@/data/music/types';
import { queryClient } from '@/lib/queryClient';
import { trackLog } from '@/playback/trackLog';
import { hasNativeTrackId, MAX_LINK_BYTES } from './links';

export type MusicProvider = 'spotify' | 'apple_music' | 'youtube_music';
export type MusicResource = 'track' | 'album' | 'playlist' | 'artist' | 'search';
export type MusicVersion = 'original' | 'official_audio' | 'music_video' | 'live' | 'remix' | 'cover' | 'acoustic' | 'other';

export interface ResolverMetadata {
  title: string;
  primaryArtist?: string;
  featuredArtists?: string[];
  album?: string;
  durationMs?: number;
  releaseYear?: number;
  isrc?: string;
  artworkUrl?: string;
  version?: MusicVersion;
}

export interface ResolvedMusicLink {
  provider: MusicProvider;
  kind: MusicResource;
  id: string;
  canonicalUrl: string;
  storefront?: string;
  browseId?: string;
  status: 'resolved' | 'partial' | 'unavailable';
  reason?: 'not_found' | 'unconfigured' | 'rate_limited' | 'upstream';
  metadata?: ResolverMetadata;
  query: string;
}

export interface LinkedTrackChoice {
  track: Track;
  version: MusicVersion;
}

export interface MusicLinkSearch {
  query: string;
  choices: LinkedTrackChoice[];
  message?: string;
}

type SearchCandidate = {
  id: string;
  metadata: ResolverMetadata & { official?: boolean };
  choice?: LinkedTrackChoice;
  destination?: string;
};

interface MatchResult {
  outcome: 'exact' | 'ambiguous' | 'fallback';
  matchId?: string;
  candidates: { id: string; score: number; version: MusicVersion }[];
}

interface EngineResolution extends MusicLinkSearch {
  match?: LinkedTrackChoice;
  destination?: string;
}

export const musicProviderNames: Record<MusicProvider, string> = {
  spotify: 'Spotify',
  apple_music: 'Apple Music',
  youtube_music: 'YouTube Music',
};

class MusicLinkError extends Error {
  constructor(message: string, readonly status?: number) {
    super(message);
  }
}

async function post<T>(path: string, body: object): Promise<T> {
  const base = config.musicResolverApiUrl;
  const url = base ? new URL(path, base).href : path;
  const response = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
    credentials: 'omit',
    referrerPolicy: 'no-referrer',
    signal: AbortSignal.timeout(10_000),
  });
  if (response.ok) return (await response.json()) as T;
  const error = (await response.json().catch(() => null)) as { message?: string } | null;
  throw new MusicLinkError(error?.message || 'Couldn’t reach the music link resolver.', response.status);
}

export function resolverMetadataQuery(url: string) {
  return queryOptions({
    queryKey: ['music-link', 'metadata', url],
    queryFn: async () => {
      if (new TextEncoder().encode(url).length > MAX_LINK_BYTES) throw new MusicLinkError('This music link is too long.', 422);
      const link = await post<ResolvedMusicLink>('/api/resolve', { url });
      trackLog.d(`music link: ${link.provider} ${link.kind} metadata ${link.status}`);
      return link;
    },
    staleTime: (query) => query.state.data?.status === 'resolved' ? 5 * 60_000 : 30_000,
    retry: false,
  });
}

export function linkLookupMessage(error: unknown) {
  if (error instanceof MusicLinkError && error.status === 422) return error.message;
  if (error instanceof MusicLinkError && error.status === 429) return 'Too many music links were opened. Try again in a moment.';
  return 'Couldn’t look up this music link right now.';
}

export function canRetryLinkLookup(error: unknown): boolean {
  return !(error instanceof MusicLinkError && error.status === 422);
}

export function originalMusicQuery(link?: ResolvedMusicLink, hint = ''): string {
  const title = link?.metadata?.title.trim();
  const artist = link?.metadata?.primaryArtist?.trim();
  return title && artist ? `${title} ${artist}` : hint.trim() || title || link?.query || '';
}

const TAKE_MARKS: [RegExp, MusicVersion][] = [
  [/\b(?:remix|mashup|bootleg)\b/i, 'remix'],
  [/\b(?:cover|karaoke)\b/i, 'cover'],
  [/\b(?:acoustic|unplugged)\b/i, 'acoustic'],
  [/\b(?:live|in concert)\b/i, 'live'],
  [/\b(?:instrumental|sped up|slowed|demo)\b/i, 'other'],
];

function displayVersion(title: string, kind: 'song' | 'video'): MusicVersion {
  const suffix = title.split(/[\[(]|\s[-–—|]\s/).slice(1).join(' ');
  const take = TAKE_MARKS.find(([pattern]) => pattern.test(suffix));
  if (take) return take[1];
  if (/\bofficial audio\b/i.test(title)) return 'official_audio';
  return kind === 'song' ? 'original' : 'music_video';
}

function trackCandidate(track: Track, kind: 'song' | 'video'): SearchCandidate {
  const [primaryArtist, ...featuredArtists] = track.artists.map((artist) => artist.name);
  const format = track.musicVideoType === 'MUSIC_VIDEO_TYPE_ATV' ? 'official_audio'
    : kind === 'video' ? 'music_video' : undefined;
  const display = displayVersion(track.title, kind);
  return {
    id: track.videoId,
    metadata: {
      title: track.title,
      primaryArtist,
      featuredArtists,
      album: track.album?.name,
      durationMs: track.durationSec ? Math.round(track.durationSec * 1000) : undefined,
      version: format,
      ...(track.musicVideoType === 'MUSIC_VIDEO_TYPE_OMV' && { official: true }),
    },
    choice: { track, version: display === 'original' ? format ?? display : display },
  };
}

function catalogCandidate(item: MusicItem): SearchCandidate {
  return {
    id: item.id,
    metadata: { title: item.title, primaryArtist: item.artists[0]?.name },
    destination: hrefFor(item) ?? undefined,
  };
}

async function searchCandidates(kind: MusicResource, query: string): Promise<SearchCandidate[]> {
  const general = queryClient.fetchQuery({ ...searchQuery(query), retry: false });
  if (kind !== 'track') {
    const results = await general;
    return [...results.top, ...results.albums, ...results.playlists, ...results.artists]
      .filter((item) => item.kind === kind).map(catalogCandidate);
  }
  // The grouped search is also rendered on the fallback page. The filtered searches
  // give the matcher a broader set of songs and videos, including alternate takes.
  const [grouped, songs, videos] = await Promise.allSettled([
    general,
    queryClient.fetchQuery({ queryKey: ['music-link', 'songs', query], queryFn: () => searchSongs(query), retry: false }),
    queryClient.fetchQuery({ queryKey: ['music-link', 'videos', query], queryFn: () => searchVideos(query), retry: false }),
  ]);
  if (grouped.status === 'rejected' && songs.status === 'rejected' && videos.status === 'rejected') throw grouped.reason;
  const items = grouped.status === 'fulfilled' ? [...grouped.value.top, ...grouped.value.songs, ...grouped.value.videos] : [];
  return [
    ...items.flatMap((item) => item.kind === 'song' || item.kind === 'video' ? [trackCandidate(toTrack(item), item.kind)] : []),
    ...(songs.status === 'fulfilled' ? songs.value.slice(0, 20).map((track) => trackCandidate(track, 'song')) : []),
    ...(videos.status === 'fulfilled' ? videos.value.slice(0, 20).map((track) => trackCandidate(track, 'video')) : []),
  ];
}

async function resolveWithEngine(link: ResolvedMusicLink, query: string): Promise<EngineResolution> {
  let fallback: EngineResolution = { query, choices: [] };
  if (hasNativeTrackId(link)) {
    try {
      const track = await fetchTrackLinks(link.id, true);
      if (track?.title) {
        const original = query || [track.title, track.artists[0]?.name].filter(Boolean).join(' ');
        const kind = track.musicVideoType && track.musicVideoType !== 'MUSIC_VIDEO_TYPE_ATV' ? 'video' : 'song';
        return { query: original, choices: [], match: trackCandidate(track, kind).choice };
      }
    } catch {
      trackLog.d('music link: YouTube Music could not load the linked track', link.id);
    }
    // A search for the title can still find the recording or an alternative.
  }
  if (!query) return fallback;
  try {
    const candidates = new Map<string, SearchCandidate>();
    for (const candidate of await searchCandidates(link.kind, query)) {
      if (!candidate.metadata.title) continue;
      const previous = candidates.get(candidate.id);
      if (previous ? candidateEvidence(candidate) > candidateEvidence(previous) : candidates.size < 40) {
        candidates.set(candidate.id, candidate);
      }
    }
    fallback = { query, choices: [...candidates.values()].flatMap((candidate) => candidate.choice ?? []) };
    // A manual query or a slug cannot establish the identity of a recording.
    if (!link.metadata?.title || !candidates.size) return fallback;
    const result = await post<MatchResult>('/api/resolve/match', {
      kind: link.kind,
      metadata: link.metadata,
      candidates: [...candidates.values()].map(({ id, metadata }) => ({ id, ...metadata })),
    });
    trackLog.d(`music link: ${result.outcome} match across ${candidates.size} candidates`);
    const ranked = result.candidates.flatMap(({ id, score, version }) => {
      const choice = candidates.get(id)?.choice;
      return choice && score > 0 ? [{ ...choice, version }] : [];
    });
    const match = result.outcome === 'exact' && result.matchId ? candidates.get(result.matchId) : undefined;
    return {
      query,
      choices: ranked,
      ...(match?.choice && {
        match: {
          track: match.choice.track,
          version: result.candidates.find(({ id }) => id === match.id)?.version ?? match.choice.version,
        },
      }),
      ...(match?.destination && { destination: match.destination }),
    };
  } catch {
    trackLog.d('music link: search or ranking failed, opening search');
    return fallback;
  }
}

function candidateEvidence({ metadata }: SearchCandidate) {
  return [metadata.primaryArtist, metadata.album, metadata.durationMs, metadata.version, metadata.official].filter(Boolean).length;
}

export function resolverEngineQuery(link: ResolvedMusicLink | undefined, query: string) {
  return queryOptions({
    queryKey: ['music-link', 'engine', link, query],
    queryFn: () => link ? resolveWithEngine(link, query) : Promise.resolve({ query, choices: [] } as EngineResolution),
    staleTime: 60_000,
    retry: false,
  });
}
