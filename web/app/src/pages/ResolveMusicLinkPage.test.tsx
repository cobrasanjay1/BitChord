// @vitest-environment happy-dom
import { QueryClientProvider } from '@tanstack/react-query';
import { act, StrictMode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { MusicItem, SearchResults, Track } from '@/data/music/types';
import { musicResolverHref, nativeYouTubeLink } from '@/data/musicLinks/links';
import type { ResolvedMusicLink } from '@/data/musicLinks/resolver';
import { queryClient } from '@/lib/queryClient';
import { asEntry } from '@/playback/queue/timeline';
import { usePlayer } from '@/state/player';
import ResolveMusicLinkPage from './ResolveMusicLinkPage';
import SearchPage from './SearchPage';

const engine = vi.hoisted(() => ({
  fetchSearch: vi.fn(),
  fetchTrackLinks: vi.fn(),
  searchSongs: vi.fn(),
  searchVideos: vi.fn(),
}));

vi.mock('@/data/music/api', async (importOriginal) => ({
  ...await importOriginal<typeof import('@/data/music/api')>(),
  ...engine,
}));

vi.mock('@/extension/useExtension', () => ({
  extensionQueryKey: ['extension', 'detect'],
  useExtension: () => ({ state: 'present', extension: { info: { capabilities: ['yt'] } } }),
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const spotifyUrl = 'https://open.spotify.com/track/11dFghVXANMlKmJXsNCbNl';
const appleUrl = 'https://music.apple.com/us/album/tide-wind/123?i=234';
const youtubeUrl = 'https://music.youtube.com/watch?v=abcdefghijk';
const source: ResolvedMusicLink = {
  provider: 'spotify',
  kind: 'track',
  id: '11dFghVXANMlKmJXsNCbNl',
  canonicalUrl: spotifyUrl,
  status: 'resolved',
  metadata: { title: 'Tide & Wind', primaryArtist: 'Rhea', durationMs: 185_000 },
  query: 'Tide & Wind Rhea',
};
const lookupPath = (url: string, q?: string) => `/resolve?${new URLSearchParams({ url, ...(q && { q }) })}`;
const artists = [{ name: 'Rhea', id: null }];
const video: Track = {
  videoId: 'opqrstuvwxy', title: 'Tide & Wind', artists, album: null,
  durationSec: 185, explicit: false, thumbnail: null, index: null, plays: null,
  musicVideoType: 'MUSIC_VIDEO_TYPE_OMV',
};
const song: Track = { ...video, videoId: '12345678901', musicVideoType: 'MUSIC_VIDEO_TYPE_ATV' };
const remix: Track = { ...song, videoId: '12345678902', title: 'Tide & Wind (Orla Remix)' };
const empty: SearchResults = { top: [], songs: [], artists: [], albums: [], playlists: [], videos: [] };
const play = vi.fn();
const togglePlay = vi.fn();
const originalPlayer = usePlayer.getState();

let host: HTMLDivElement;
let root: Root;

beforeEach(() => {
  queryClient.clear();
  usePlayer.setState({ ...originalPlayer, playLinkedTrack: play, togglePlay });
  play.mockReset();
  togglePlay.mockReset();
  engine.fetchSearch.mockReset().mockResolvedValue(empty);
  engine.fetchTrackLinks.mockReset().mockResolvedValue(null);
  engine.searchSongs.mockReset().mockResolvedValue([]);
  engine.searchVideos.mockReset().mockResolvedValue([]);
  vi.spyOn(console, 'debug').mockImplementation(() => {});
  host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
});

afterEach(() => {
  act(() => root.unmount());
  host.remove();
  queryClient.clear();
  usePlayer.setState(originalPlayer);
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function Address() {
  const { pathname, search } = useLocation();
  return <output data-address="">{pathname + search}</output>;
}

function renderAt(path: string) {
  act(() => root.render(
    <StrictMode>
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={[path]}>
          <Address />
          <Routes>
            <Route path="/resolve" element={<ResolveMusicLinkPage />} />
            <Route path="/search" element={<SearchPage />} />
            <Route path="/playlist/:id" element={<p>Playlist details</p>} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>
    </StrictMode>,
  ));
}

async function settled(check: () => void) {
  await vi.waitFor(async () => {
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });
    check();
  });
}

function setInput(input: HTMLInputElement, value: string) {
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value);
  input.dispatchEvent(new Event('input', { bubbles: true }));
}

function submit(input: HTMLInputElement, value: string) {
  act(() => setInput(input, value));
  act(() => input.form!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })));
}

function searchInput() {
  return host.querySelector<HTMLInputElement>('input[aria-label="Search"]');
}

function provider(sourceLink: ResolvedMusicLink, result?: object, status = 200) {
  const fetchMock = vi.fn((path: string, _init: RequestInit) => Promise.resolve(
    path.endsWith('/match')
      ? Response.json(result ?? { outcome: 'fallback', candidates: [] })
      : Response.json(sourceLink, { status }),
  ));
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

describe('music link route', () => {
  it('requests and hands a confident Spotify match to the current player once', async () => {
    const duplicate: MusicItem = {
      id: song.videoId, title: song.title, kind: 'song', subtitle: '', artists: [],
      album: null, thumbnail: null, wide: false, durationSec: null, explicit: false,
    };
    engine.fetchSearch.mockResolvedValue({ ...empty, top: [duplicate] });
    engine.searchSongs.mockResolvedValue([song]);
    const fetchMock = provider(source, {
      outcome: 'exact', matchId: song.videoId, candidates: [{ id: song.videoId, score: 91, version: 'official_audio' }],
    });
    renderAt(lookupPath(spotifyUrl));
    await settled(() => expect(play).toHaveBeenCalledTimes(1));
    expect(play).toHaveBeenCalledWith(song, { title: song.title, type: 'other' });
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(JSON.parse(fetchMock.mock.calls[0]![1].body as string)).toEqual({ url: spotifyUrl });
    expect(JSON.parse(fetchMock.mock.calls[1]![1].body as string).candidates).toEqual([expect.objectContaining({
      id: song.videoId, primaryArtist: 'Rhea', durationMs: 185_000, version: 'official_audio',
    })]);
    expect(host.textContent).toContain('Matched track');
  });

  it('waits for Play when automatic playback is disabled', async () => {
    usePlayer.setState({ autoplayMusicLinks: false });
    engine.searchSongs.mockResolvedValue([song]);
    provider(source, {
      outcome: 'exact', matchId: song.videoId, candidates: [{ id: song.videoId, score: 91, version: 'official_audio' }],
    });
    renderAt(lookupPath(spotifyUrl));
    const button = () => host.querySelector<HTMLButtonElement>('button[aria-label="Play Tide & Wind (Official audio)"]');
    await settled(() => expect(button()).not.toBeNull());
    expect(play).not.toHaveBeenCalled();
    act(() => button()!.click());
    expect(play).toHaveBeenCalledTimes(1);
  });

  it('opens the original editable Apple Music query for ambiguous matches and plays a chosen remix', async () => {
    engine.searchSongs.mockResolvedValue([song, remix]);
    engine.searchVideos.mockResolvedValue([video]);
    const fetchMock = provider({ ...source, provider: 'apple_music', id: '234', canonicalUrl: appleUrl }, {
      outcome: 'ambiguous',
      candidates: [
        { id: video.videoId, score: 88, version: 'music_video' },
        { id: song.videoId, score: 87, version: 'official_audio' },
        { id: remix.videoId, score: 62, version: 'remix' },
      ],
    });
    renderAt(lookupPath(appleUrl, 'A different query'));
    await settled(() => expect(searchInput()?.value).toBe(source.query));
    expect(engine.fetchSearch).toHaveBeenCalledWith(source.query);
    expect(play).not.toHaveBeenCalled();
    expect(host.textContent).toContain('Music video');
    expect(host.textContent).toContain('Remix');
    expect(JSON.parse(fetchMock.mock.calls[1]![1].body as string).candidates).toContainEqual(expect.objectContaining({
      id: video.videoId, official: true, version: 'music_video',
    }));
    const button = host.querySelector<HTMLButtonElement>('button[aria-label="Play Tide & Wind (Orla Remix) (Remix)"]');
    act(() => button!.click());
    expect(play).toHaveBeenCalledWith(remix, { title: remix.title, type: 'other' });
    submit(searchInput()!, 'Tide & Wind acoustic');
    await settled(() => expect(host.querySelector('[data-address]')?.textContent).toBe('/search?q=Tide+%26+Wind+acoustic'));
    expect(host.textContent).not.toContain('Versions on YouTube Music');
  });

  it('preserves the exact query when the engine finds nothing', async () => {
    const fetchMock = provider(source);
    renderAt(lookupPath(spotifyUrl));
    await settled(() => expect(searchInput()?.value).toBe(source.query));
    expect(host.textContent).toContain('No Results');
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(play).not.toHaveBeenCalled();
  });

  it('plays a native YouTube Music link when the API has no YouTube key', async () => {
    const fetchMock = provider({
      provider: 'youtube_music', kind: 'track', id: 'abcdefghijk', canonicalUrl: youtubeUrl,
      status: 'unavailable', reason: 'unconfigured', query: '',
    });
    engine.fetchTrackLinks.mockResolvedValue({ ...song, videoId: 'abcdefghijk' });
    renderAt(lookupPath(youtubeUrl));
    await settled(() => expect(play).toHaveBeenCalledTimes(1));
    expect(engine.fetchTrackLinks).toHaveBeenCalledWith('abcdefghijk', true);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it('opens a native album list when the resolver server is down', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Network unavailable')));
    renderAt(lookupPath('https://music.youtube.com/playlist?list=OLAK5uy_123'));
    await settled(() => expect(host.querySelector('[data-address]')?.textContent).toBe('/playlist/VLOLAK5uy_123'));
    expect(play).not.toHaveBeenCalled();
  });

  it('keeps a supplied query for a deleted track with no metadata', async () => {
    provider({
      provider: 'youtube_music', kind: 'track', id: 'abcdefghijk', canonicalUrl: youtubeUrl,
      status: 'unavailable', reason: 'not_found', query: '',
    });
    engine.fetchTrackLinks.mockRejectedValue(new Error('Video is unavailable'));
    renderAt(lookupPath(youtubeUrl, 'Tide & Wind Rhea'));
    await settled(() => expect(searchInput()?.value).toBe('Tide & Wind Rhea'));
    expect(engine.fetchTrackLinks).toHaveBeenCalledWith('abcdefghijk', true);
    expect(play).not.toHaveBeenCalled();
  });

  it('uses a supplied query when the provider can only identify a title', async () => {
    provider({ ...source, status: 'partial', metadata: { title: 'Tide & Wind' }, query: 'Tide & Wind' });
    renderAt(lookupPath(spotifyUrl, source.query));
    await settled(() => expect(searchInput()?.value).toBe(source.query));
    expect(engine.fetchSearch).toHaveBeenCalledWith(source.query);
  });

  it('offers a manual search when the catalog provides no metadata or words to search', async () => {
    provider({ ...source, status: 'unavailable', reason: 'upstream', metadata: undefined, query: '' });
    renderAt(lookupPath(spotifyUrl));
    const field = () => host.querySelector<HTMLInputElement>('input[aria-label="Song title and artist"]');
    await settled(() => expect(field()).not.toBeNull());
    submit(field()!, source.query);
    await settled(() => expect(searchInput()?.value).toBe(source.query));
  });

  it('keeps the normal search available when the match service fails', async () => {
    engine.searchSongs.mockResolvedValue([remix]);
    vi.stubGlobal('fetch', vi.fn((path: string) => path.endsWith('/match')
      ? Promise.reject(new TypeError('Network unavailable'))
      : Promise.resolve(Response.json(source))));
    renderAt(lookupPath(spotifyUrl));
    await settled(() => expect(searchInput()?.value).toBe(source.query));
    expect(host.textContent).toContain('Orla Remix');
    expect(play).not.toHaveBeenCalled();
  });

  it('accepts a link pasted in normal search and rejects unsupported hosts', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(Response.json({ error: 'unsupported', message: 'Unsupported music link.' }, { status: 422 })));
    vi.stubGlobal('fetch', fetchMock);
    renderAt('/search?q=music');
    submit(searchInput()!, youtubeUrl);
    await settled(() => expect(host.textContent).toContain('Unsupported music link.'));
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(engine.fetchTrackLinks).not.toHaveBeenCalled();
    expect(musicResolverHref('https://music.youtube.com.example/watch?v=abcdefghijk')).toBeNull();
    expect(nativeYouTubeLink('https://music.youtube.com/watch?v=bad')).toBeNull();
  });

  it('inserts a linked match without discarding the player’s queue', () => {
    const previous = asEntry(song, 'context', null);
    const upcoming = asEntry(remix, 'user', null);
    usePlayer.setState({ queue: [previous, upcoming], index: 0, playLinkedTrack: originalPlayer.playLinkedTrack });
    const player = usePlayer.getState();
    player.playLinkedTrack(video, { title: video.title, type: 'other' });
    expect(usePlayer.getState().queue).toEqual([previous, expect.objectContaining({ track: video }), upcoming]);
    expect(usePlayer.getState().index).toBe(1);
    player.playLinkedTrack(video, { title: video.title, type: 'other' });
    expect(usePlayer.getState().queue).toHaveLength(3);
  });
});
