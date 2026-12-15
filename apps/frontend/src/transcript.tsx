import React from 'react';

// Speaker-labelled transcripts are lines of "[00:01:02] Speaker 1: text".
const SPEAKER_LINE = /^\[(\d+):(\d{2}):(\d{2})\] ([^:]+): (.*)$/;

export function Transcript({ text, onSeek }: { text: string; onSeek?: (seconds: number) => void }) {
  const lines = text.split('\n').filter((line) => line.trim());
  const turns = lines.map((line) => SPEAKER_LINE.exec(line));
  if (!turns.length || turns.some((turn) => !turn)) return <div className="transcript prose">{text}</div>;

  return (
    <div className="transcript turns">
      {turns.map((turn, index) => {
        const [, hours, minutes, seconds, speaker, words] = turn!;
        const at = Number(hours) * 3600 + Number(minutes) * 60 + Number(seconds);
        const stamp = Number(hours) ? `${Number(hours)}:${minutes}:${seconds}` : `${Number(minutes)}:${seconds}`;
        return (
          <div className="turn" key={index}>
            {onSeek ? <button type="button" className="stamp" onClick={() => onSeek(at)} title="Play from here">{stamp}</button> : <span className="stamp">{stamp}</span>}
            <p>{turns[index - 1]?.[4] !== speaker && <span className="speaker">{speaker}</span>}{words}</p>
          </div>
        );
      })}
    </div>
  );
}
