import { useQuery } from '@tanstack/react-query';
import { useEffect, useRef, type SubmitEvent } from 'react';
import { Navigate, useNavigate, useSearchParams } from 'react-router';
import { PageHeader } from '@/components/PageHeader';
import { PrefetchLink } from '@/components/PrefetchLink';
import { MusicLinkChoices } from '@/components/music/MusicLinkChoices';
import { NeedsExtension } from '@/components/music/States';
import { useYouTubeReady } from '@/data/music/queries';
import { hasNativeTrackId, musicSearchHref, nativeMusicDestination, nativeYouTubeLink, readResolverUrl } from '@/data/musicLinks/links';
import {
  canRetryLinkLookup,
  linkLookupMessage,
  musicProviderNames,
  originalMusicQuery,
  resolverEngineQuery,
  resolverMetadataQuery,
  type MusicLinkSearch,
} from '@/data/musicLinks/resolver';
import { controlsLocked } from '@/party/listenTogether';
import { usePlayer } from '@/state/player';
import { settingsUi } from './settingsStyles';

export default function ResolveMusicLinkPage() {
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const input = params.get('url')?.trim() ?? '';
  const wrapped = readResolverUrl(input);
  const url = wrapped?.get('url')?.trim() || input;
  const hint = params.get('q') ?? wrapped?.get('q') ?? '';
  const metadata = useQuery({ ...resolverMetadataQuery(url), enabled: !!url });
  const canRetry = metadata.isError && canRetryLinkLookup(metadata.error);
  const link = metadata.data ?? (canRetry ? nativeYouTubeLink(url) ?? undefined : undefined);
  const query = originalMusicQuery(link, hint);
  const nativeDestination = link ? nativeMusicDestination(link) : null;
  const { ready, missing } = useYouTubeReady();
  const canSearch = !!link && !nativeDestination && (!!query || hasNativeTrackId(link));
  const engine = useQuery({ ...resolverEngineQuery(link, query), enabled: ready && canSearch });
  const result = engine.data;
  const match = result?.match;
  const failed = usePlayer((s) => !!match && s.status === 'error' &&
    (s.nowPlaying?.videoId === match.track.videoId || !!s.nowPlaying?.aliasVideoIds?.includes(match.track.videoId)));
  const autoplayAttempt = useRef<string | null>(null);

  useEffect(() => {
    if (!match) return;
    const key = `${url} ${match.track.videoId}`;
    if (autoplayAttempt.current === key) return;
    autoplayAttempt.current = key;
    const player = usePlayer.getState();
    if (player.autoplayMusicLinks && !controlsLocked()) {
      player.playLinkedTrack(match.track, { title: match.track.title, type: 'other' });
    }
  }, [url, match]);

  const search: MusicLinkSearch = {
    query: result?.query || query,
    choices: result?.choices ?? [],
    ...(failed && { message: 'Playback is unavailable for this match. Choose another version.' }),
  };
  const destination = nativeDestination || result?.destination;
  if (destination) return <Navigate to={destination} replace />;
  if (search.query && (failed || (!match && (result || missing || (metadata.isError && !link))))) {
    return <Navigate to={musicSearchHref(search.query)} state={{ musicLink: search }} replace />;
  }

  const waitingForMetadata = !!url && metadata.isPending;
  const waitingForEngine = canSearch && (ready ? engine.isPending : !missing);
  const waiting = waitingForMetadata || waitingForEngine;
  const message = !waiting && !match && url && (
    metadata.isError && !link ? linkLookupMessage(metadata.error)
      : link?.reason === 'rate_limited' ? 'The music provider is busy. Try this link again in a moment.'
        : !missing ? 'Music information isn’t available for this link. Search by title and artist.'
          : null
  );

  const open = (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault();
    const value = String(new FormData(event.currentTarget).get('url') ?? '').trim();
    if (!value) return;
    const owned = readResolverUrl(value);
    if (value === input) {
      if (metadata.isError || link?.status !== 'resolved') void metadata.refetch();
      return;
    }
    setParams(owned?.has('url') ? owned : { url: value }, { replace: true });
  };

  return (
    <>
      <PageHeader title="Open a music link" back fallback="/search" />
      <form className="mx-(--body-gutter) mt-5 flex max-w-[640px] gap-2" onSubmit={open}>
        <input
          key={input}
          className={settingsUi.inputWide}
          aria-label="Music link"
          placeholder="Paste a Spotify, Apple Music or YouTube Music link"
          inputMode="url"
          type="text"
          name="url"
          defaultValue={input}
          autoComplete="off"
          spellCheck={false}
          required
        />
        <button type="submit" className={settingsUi.primaryButton}>Open</button>
      </form>
      {waiting && <p role="status" className="mx-(--body-gutter) mt-4 type-callout text-secondary">Looking up your music link…</p>}
      {message && <p role="status" className="mx-(--body-gutter) mt-4 type-callout text-secondary">{message}</p>}
      {!waiting && !match && url && (
        <form
          className="mx-(--body-gutter) mt-4 flex max-w-[640px] gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            const titleAndArtist = String(new FormData(event.currentTarget).get('query') ?? '').trim();
            if (titleAndArtist) void navigate(musicSearchHref(titleAndArtist), { replace: true });
          }}
        >
          <input className={settingsUi.inputWide} name="query" type="search" aria-label="Song title and artist" placeholder="Song title and artist" required />
          <button type="submit" className={settingsUi.secondaryButton}>Search</button>
        </form>
      )}
      {missing && url && !match && <NeedsExtension />}
      {link && match && (
        <>
          <MusicLinkChoices title="Matched track" choices={[match]} />
          <div className="mx-(--body-gutter) mt-4 flex flex-wrap items-center gap-4 type-callout-emphasized text-key">
            <PrefetchLink
              className="hover:underline"
              to={musicSearchHref(search.query)}
              state={{ musicLink: search }}
            >
              Find more versions
            </PrefetchLink>
            <a href={link.canonicalUrl} target="_blank" rel="noreferrer" className="hover:underline">
              Original on {musicProviderNames[link.provider]}
            </a>
          </div>
        </>
      )}
    </>
  );
}
