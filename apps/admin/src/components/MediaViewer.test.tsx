import { act, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { MediaProvider, MediaThumb, guessKind } from './MediaViewer';

const photos = [
  { kind: 'image' as const, url: 'https://cdn.test/a.jpg', title: 'Rita · photo 1' },
  { kind: 'image' as const, url: 'https://cdn.test/b.jpg', title: 'Rita · photo 2' },
];

describe('media viewer', () => {
  it('opens a photo in the app, zooms, moves through the gallery and closes on Esc', async () => {
    const user = userEvent.setup();
    render(
      <MediaProvider>
        <MediaThumb items={photos} index={0}>
          <img src={photos[0].url} alt="thumb" />
        </MediaThumb>
      </MediaProvider>,
    );
    await user.click(screen.getByRole('button', { name: 'Open Rita · photo 1' }));
    expect(screen.getByRole('dialog')).toHaveTextContent('Rita · photo 1 · 1 of 2');
    await user.click(screen.getByRole('button', { name: 'Zoom in' }));
    await user.click(screen.getByRole('button', { name: 'Zoom in' }));
    expect(screen.getByText('225%')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Fit' }));
    expect(screen.getByText('100%')).toBeInTheDocument();
    fireEvent.keyDown(window, { key: 'ArrowRight' });
    expect(screen.getByRole('dialog')).toHaveTextContent('Rita · photo 2 · 2 of 2');
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('plays video with sound and controls', async () => {
    const user = userEvent.setup();
    render(
      <MediaProvider>
        <MediaThumb items={[{ kind: 'video', url: 'https://cdn.test/r.mp4', title: 'Reel by Asha' }]}>
          <span>thumb</span>
        </MediaThumb>
      </MediaProvider>,
    );
    await user.click(screen.getByRole('button', { name: 'Play Reel by Asha' }));
    const video = screen.getByRole('dialog').querySelector('video')!;
    expect(video.tagName).toBe('VIDEO');
    expect(video.controls).toBe(true);
    expect(video.muted).toBe(false);
    act(() => {
      fireEvent.error(video);
    });
    expect(screen.getByText(/could not be played/)).toBeInTheDocument();
  });

  it('guesses the media kind', () => {
    expect(guessKind('https://x/y.mp4?sig=1')).toBe('video');
    expect(guessKind('https://x/y.jpg')).toBe('image');
    expect(guessKind('https://x/y', 'video/mp4')).toBe('video');
  });
});
