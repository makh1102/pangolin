import React, { useState } from 'react';
import { Icon } from './icons';

const SPEEDS = [1, 1.25, 1.5, 2];

export function clock(seconds: number) {
  if (!Number.isFinite(seconds) || seconds < 0) return '0:00';
  const total = Math.floor(seconds);
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const rest = String(total % 60).padStart(2, '0');
  return hours ? `${hours}:${String(minutes).padStart(2, '0')}:${rest}` : `${minutes}:${rest}`;
}

export function toggleAudio(audio: HTMLAudioElement | null) {
  if (!audio) return;
  if (audio.paused) audio.play().catch(() => {});
  else audio.pause();
}

export function Player({ src, audioRef }: { src: string; audioRef: React.RefObject<HTMLAudioElement | null> }) {
  const [playing, setPlaying] = useState(false);
  const [time, setTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [speed, setSpeed] = useState(1);
  const played = duration ? (time / duration) * 100 : 0;

  const cycleSpeed = () => {
    const next = SPEEDS[(SPEEDS.indexOf(speed) + 1) % SPEEDS.length];
    setSpeed(next);
    if (audioRef.current) audioRef.current.playbackRate = next;
  };

  return (
    <div className="player">
      <audio
        ref={audioRef}
        src={src}
        preload="metadata"
        onPlay={() => setPlaying(true)}
        onPause={() => setPlaying(false)}
        onTimeUpdate={(event) => setTime(event.currentTarget.currentTime)}
        onDurationChange={(event) => setDuration(Number.isFinite(event.currentTarget.duration) ? event.currentTarget.duration : 0)}
      />
      <button type="button" className="play" onClick={() => toggleAudio(audioRef.current)} aria-label={playing ? 'Pause' : 'Play'}>
        <svg viewBox="0 0 16 16" aria-hidden="true"><path d={playing ? 'M4.5 3.5h2.5v9H4.5zM9 3.5h2.5v9H9z' : 'M5 3.2v9.6L12.8 8z'} /></svg>
      </button>
      <span className="time">{clock(time)}</span>
      <input
        className="seek"
        type="range"
        min={0}
        max={duration || 1}
        step="any"
        value={Math.min(time, duration || 1)}
        style={{ '--played': `${played}%` } as React.CSSProperties}
        onChange={(event) => {
          const next = Number(event.target.value);
          setTime(next);
          if (audioRef.current) audioRef.current.currentTime = next;
        }}
        aria-label="Seek"
        aria-valuetext={`${clock(time)} of ${clock(duration)}`}
      />
      <span className="time">{clock(duration)}</span>
      <button type="button" className="ghost speed" onClick={cycleSpeed} aria-label={`Playback speed ${speed}×`}>{speed}×</button>
      <a className="ghost icon-only" href={src} download title="Download audio" aria-label="Download audio"><Icon name="download" /></a>
    </div>
  );
}
