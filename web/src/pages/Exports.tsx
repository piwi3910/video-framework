import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { api } from '../api/client';
import type { RunOptions } from '../api/client';
import { useAction } from '../api/hooks';
import { keys } from '../api/keys';
import type { AssetFile, Export, ID } from '../api/types';
import { Alert, Button, Checkbox, Icon } from '../azrty';
import { Load, Media, Section, StatusBadge } from '../ui/common';
import { ago, duration, fileSize, plural, timecode } from '../ui/format';
import { EXPORT_STATUS } from '../ui/labels';
import { FormDialog } from '../ui/overlay';
import { NOW, ScheduleFields, toRunOptions } from '../ui/schedule';
import { JobChain } from './jobs';

function ExportDialog({ episodeId, onClose }: { episodeId: ID; onClose: () => void }) {
  const [unapproved, setUnapproved] = useState(false);
  const [captions, setCaptions] = useState(true);
  const [music, setMusic] = useState(true);
  const [schedule, setSchedule] = useState(NOW);
  const tracks = useQuery({ queryKey: keys.music(episodeId), queryFn: () => api.music(episodeId) });
  const track = tracks.data?.find((item) => item.chosen);
  const start = useAction((options: RunOptions) => api.createExport(episodeId, { include_unapproved: unapproved, captions, ...(music ? {} : { music }), ...options }), {
    stale: [keys.exports(episodeId), ['jobs'], keys.queue], done: (made) => `Export ${made.number} queued`, shown: true,
  });
  return (
    <FormDialog
      title="Export episode" description="Joins the shots of all scenes, in order, into one video. It uses the takes as they are now."
      submitLabel={schedule.later ? 'Schedule' : 'Export episode'} submitIcon={schedule.later ? 'calendar-clock' : 'film'}
      onSubmit={() => start.mutateAsync(toRunOptions(schedule))} onClose={onClose}
    >
      <Checkbox
        checked={unapproved} onChange={(e) => setUnapproved(e.target.checked)} label="Include unapproved shots"
        hint="Uses their newest take. Shots without a video are left out."
      />
      <Checkbox
        checked={captions} onChange={(e) => setCaptions(e.target.checked)} label="Captions"
        hint="Shows the spoken words in the picture, and saves them as an SRT file too."
      />
      <Checkbox
        checked={music && track !== undefined} disabled={!track} onChange={(e) => setMusic(e.target.checked)} label="Music"
        hint={track ? `Puts track ${track.number} under the sound, and lowers it while someone speaks.` : 'Compose a track in the Music section first.'}
      />
      <ScheduleFields value={schedule} onChange={setSchedule} nowHint="Needs no model, so it does not wait for a GPU." />
    </FormDialog>
  );
}

function DownloadLink({ file, label, text = 'Download' }: { file: AssetFile; label: string; text?: string }) {
  return <a className="az-btn az-btn--secondary az-btn--sm" href={file.url} download={file.name} aria-label={label}><Icon name="download" size={13} />{text}</a>;
}

/** Shorts, TikTok and Reels: 3 minutes is the longest Short, and the longest Reel shown to new viewers. TikTok pays from 1 minute. */
function lengthNote(seconds: number): string {
  if (seconds > 180) return 'Longer than 3 minutes, so YouTube will not treat it as a Short and Instagram will not recommend it to new viewers.';
  if (seconds < 60) return 'Fits Shorts, TikTok and Reels. TikTok only pays for videos of 1 minute or more.';
  return 'The length fits Shorts, TikTok and Reels.';
}

function Newest({ item, media }: { item: Export; media: AssetFile }) {
  return (
    <div className="az-card st-export">
      <Media file={media} alt={`Export ${item.number}`} controls />
      <div className="st-export__body">
        <div className="st-inline st-inline--spread">
          <h3 className="st-card__title">Export {item.number}</h3>
          <div className="st-inline">
            {item.subtitles && <DownloadLink file={item.subtitles} label={`Download the captions of export ${item.number}`} text="SRT" />}
            <DownloadLink file={media} label={`Download export ${item.number}`} />
          </div>
        </div>
        <div className="st-meta"><span>{duration(item.duration_s * 1000)}</span><span>{fileSize(media.size)}</span><span>{ago(item.created_at)}</span></div>
        <p className="muted">{lengthNote(item.duration_s)}</p>
        {item.outdated && <Alert tone="warn" icon="history" title="This export is outdated">The takes or the music of this episode changed after it was made. Export again to use them.</Alert>}
        {item.missing.length > 0 && (
          <Alert tone="warn" title={`${plural(item.missing.length, 'shot')} left out`}>
            They had no video yet: {item.missing.join(', ')}.
          </Alert>
        )}
        {item.uncaptioned.length > 0 && (
          <Alert tone="warn" title={`${plural(item.uncaptioned.length, 'shot')} without captions`}>
            Nothing says when the lines are spoken, or the font lacks their letters: {item.uncaptioned.join(', ')}. The job of this export has the reasons.
          </Alert>
        )}
        <details className="st-details">
          <summary>{plural(item.shots.length, 'shot')} in this video</summary>
          <ol className="st-cues">
            {item.shots.map((shot) => <li key={shot.shot_id}><span className="mono muted">{timecode(shot.start_s)}</span><span>{shot.title}</span></li>)}
          </ol>
        </details>
      </div>
    </div>
  );
}

/** The job behind an export that is not finished, with its progress, error and actions. */
function ExportJob({ item }: { item: Export }) {
  const job = useQuery({ queryKey: keys.job(item.job_id), queryFn: () => api.job(item.job_id) });
  return <Load query={job}>{(data) => <JobChain jobs={[data]} />}</Load>;
}

export function ExportSection({ episodeId }: { episodeId: ID }) {
  const exports = useQuery({ queryKey: keys.exports(episodeId), queryFn: () => api.exports(episodeId) });
  const [asking, setAsking] = useState(false);
  const working = exports.data?.[0]?.status === 'working';
  return (
    <Section title="Export" actions={<Button size="sm" icon="film" disabled={!exports.data || working} onClick={() => setAsking(true)}>{working ? 'Exporting' : 'Export episode'}</Button>}>
      <Load query={exports}>
        {(list) => {
          const done = list.find((item) => item.media !== null);
          const latest = list[0];
          const rest = list.filter((item) => item !== done && item !== latest);
          return (
            <>
              {list.length === 0 && <p className="st-text muted">Export the episode to join its approved shots into one video.</p>}
              {latest && latest !== done && <ExportJob item={latest} />}
              {done?.media && <Newest key={done.id} item={done} media={done.media} />}
              {rest.length > 0 && (
                <details className="st-details">
                  <summary>{plural(rest.length, 'older export')}</summary>
                  <ul className="st-list az-card">
                    {rest.map((item) => (
                      <li key={item.id} className="st-list__row">
                        <div className="st-list__text">
                          <span>Export {item.number}</span>
                          <span className="muted">{ago(item.created_at)}, {item.status === 'error' ? item.error : duration(item.duration_s * 1000)}</span>
                        </div>
                        {item.media ? <DownloadLink file={item.media} label={`Download export ${item.number}`} /> : <StatusBadge info={EXPORT_STATUS[item.status]} />}
                      </li>
                    ))}
                  </ul>
                </details>
              )}
            </>
          );
        }}
      </Load>
      {asking && <ExportDialog episodeId={episodeId} onClose={() => setAsking(false)} />}
    </Section>
  );
}
