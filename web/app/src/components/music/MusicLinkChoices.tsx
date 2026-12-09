import { Artwork } from '@/components/music/Artwork';
import { formatDuration } from '@/components/music/links';
import { PauseIcon, PlayIcon } from '@/components/icons/Transport';
import type { LinkedTrackChoice, MusicVersion } from '@/data/musicLinks/resolver';
import { controlsLocked, useParty } from '@/party/listenTogether';
import { usePlayer } from '@/state/player';

const VERSION_LABELS: Record<MusicVersion, string> = {
  original: 'Original',
  official_audio: 'Official audio',
  music_video: 'Music video',
  live: 'Live',
  remix: 'Remix',
  cover: 'Cover',
  acoustic: 'Acoustic',
  other: 'Alternate version',
};

function LinkedTrackRow({ choice }: { choice: LinkedTrackChoice }) {
  const { track } = choice;
  const current = usePlayer((s) => s.nowPlaying?.videoId === track.videoId || !!s.nowPlaying?.aliasVideoIds?.includes(track.videoId));
  const playing = usePlayer((s) => current && s.status === 'playing');
  const locked = useParty(controlsLocked);
  const detail = [track.artists.map((artist) => artist.name).join(', '), VERSION_LABELS[choice.version], formatDuration(track.durationSec)]
    .filter(Boolean).join(' · ');
  return (
    <li>
      <button
        type="button"
        className="flex w-full items-center gap-3 rounded-[8px] bg-quinary px-3 py-2 text-start hover:bg-quaternary disabled:opacity-60"
        aria-label={`${playing ? 'Pause' : 'Play'} ${track.title} (${VERSION_LABELS[choice.version]})`}
        disabled={locked && !current}
        onClick={() => {
          const player = usePlayer.getState();
          if (current) player.togglePlay();
          else player.playLinkedTrack(track, { title: track.title, type: 'other' });
        }}
      >
        <div className="w-10 shrink-0">
          <Artwork src={track.thumbnail} displayWidth={40} radius="var(--radius-artwork-small)" />
        </div>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate type-body-emphasized">{track.title}</span>
          <span className="truncate type-callout text-secondary">{detail}</span>
        </span>
        {playing ? <PauseIcon size={17} /> : <PlayIcon size={17} />}
      </button>
    </li>
  );
}

export function MusicLinkChoices({ title, choices }: { title: string; choices: LinkedTrackChoice[] }) {
  if (!choices.length) return null;
  return (
    <section aria-label={title} className="mx-(--body-gutter) mt-6">
      <h2 className="mb-3 type-title-2-emphasized">{title}</h2>
      <ul className="grid grid-cols-2 gap-2 max-md:grid-cols-1">
        {choices.map((choice) => <LinkedTrackRow key={choice.track.videoId} choice={choice} />)}
      </ul>
    </section>
  );
}
