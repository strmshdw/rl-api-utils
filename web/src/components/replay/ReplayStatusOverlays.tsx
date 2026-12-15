import React, { Component } from 'react';
import {
  ReplayErrorGuidance,
  ReplayFetchProgress,
  ReplaySource,
  ReplayStatusResponse,
  formatBytes,
} from './replayApi';

export type ReplayLoadPhase =
  | 'checking'
  | 'searching_ballchasing'
  | 'downloading'
  | 'parsing'
  | 'ready'
  | 'unavailable'
  | 'error';

export class ViewerErrorBoundary extends Component<
  { onError?: (err: Error) => void; children: React.ReactNode },
  { error: Error | null }
> {
  state: { error: Error | null } = { error: null };

  static getDerivedStateFromError(error: Error): { error: Error } {
    return { error };
  }

  componentDidCatch(error: Error): void {
    this.props.onError?.(error);
  }

  render(): React.ReactNode {
    if (this.state.error) {
      return (
        <div
          data-testid="replay-webgl-error"
          className="flex flex-col items-center justify-center gap-3 p-8 text-center bg-black text-ink h-full min-h-[380px]"
        >
          <span className="text-loss font-extrabold text-base uppercase tracking-wider">
            3D VIEWER RENDER ERROR
          </span>
          <p className="text-sm text-muted max-w-md font-sans">
            {this.state.error.message || 'WebGL2 context could not be initialized.'}
          </p>
        </div>
      );
    }
    return this.props.children;
  }
}

interface ReplayLoadingOverlayProps {
  phase: 'checking' | 'searching_ballchasing' | 'downloading' | 'parsing';
  resolvedSource: ReplaySource | 'local_file' | null;
  resolvedFilename: string;
  progress: ReplayFetchProgress | null;
  onCancelDownload: () => void;
}

export const ReplayLoadingOverlay: React.FC<ReplayLoadingOverlayProps> = ({
  phase,
  resolvedSource,
  resolvedFilename,
  progress,
  onCancelDownload,
}) => (
  <div
    data-testid="replay-status-overlay"
    data-phase={phase}
    className="absolute inset-0 z-20 flex flex-col items-center justify-center gap-4 p-8 bg-[#050811]/95 text-center"
  >
    <div className="flex flex-col items-center gap-2 max-w-lg w-full">
      <span className="text-xs font-extrabold uppercase tracking-widest text-blue-ink">
        {phase === 'checking'
          ? 'CHECKING REPLAY AVAILABILITY…'
          : phase === 'searching_ballchasing'
          ? 'SEARCHING BALLCHASING ARCHIVE…'
          : phase === 'downloading'
          ? resolvedSource === 'ballchasing'
            ? 'DOWNLOADING REPLAY FROM BALLCHASING…'
            : resolvedSource === 'cache'
            ? 'LOADING FROM LOCAL BALLCHASING CACHE…'
            : 'LOADING LOCAL REPLAY FILE…'
          : 'PARSING REPLAY IN WASM & INITIALIZING 3D ARENA…'}
      </span>

      {resolvedFilename && (
        <span className="text-xs t-font-mono text-muted truncate max-w-full">
          {resolvedFilename}
        </span>
      )}

      {/* Streaming Byte Progress Bar */}
      <div className="w-full max-w-md h-2 bg-line-2 overflow-hidden mt-1">
        {phase === 'downloading' && progress?.percent != null ? (
          <div
            data-testid="replay-progress-bar"
            className="h-full bg-blue-ink transition-[width] duration-150"
            style={{ width: `${progress.percent}%` }}
          />
        ) : (
          <div className="h-full w-1/3 bg-blue-ink animate-pulse" />
        )}
      </div>

      {phase === 'downloading' && progress && (
        <span data-testid="replay-progress-text" className="text-xs t-font-mono text-ink-2">
          {formatBytes(progress.loadedBytes)}
          {progress.totalBytes ? ` / ${formatBytes(progress.totalBytes)}` : ''}
          {progress.percent != null ? ` (${progress.percent}%)` : ''}
        </span>
      )}

      {(phase === 'downloading' || phase === 'searching_ballchasing') && (
        <button
          type="button"
          data-testid="replay-cancel-btn"
          onClick={onCancelDownload}
          className="mt-2 px-4 py-1.5 t-bg-page bg-page border border-outline text-xs font-extrabold uppercase tracking-wider text-muted hover:text-loss hover:border-loss t-radius cursor-pointer"
        >
          CANCEL
        </button>
      )}
    </div>
  </div>
);

interface ReplayErrorOverlayProps {
  phase: 'unavailable' | 'error';
  guidance: ReplayErrorGuidance;
  statusInfo: ReplayStatusResponse | null;
  onSearchBallchasing: () => void;
  onRetry: () => void;
  onLoadLocal: () => void;
}

export const ReplayErrorOverlay: React.FC<ReplayErrorOverlayProps> = ({
  phase,
  guidance,
  statusInfo,
  onSearchBallchasing,
  onRetry,
  onLoadLocal,
}) => (
  <div
    data-testid="replay-error-state"
    data-phase={phase}
    className="absolute inset-0 z-20 flex flex-col items-center justify-center p-8 bg-[#050811] text-center"
  >
    <div className="max-w-lg w-full t-bg-panel bg-panel border border-line p-6 flex flex-col items-center gap-3 t-radius">
      <span
        className={`text-sm font-extrabold uppercase tracking-widest ${
          phase === 'error' ? 'text-loss' : 'text-orange-ink'
        }`}
      >
        {guidance.title}
      </span>
      <p className="text-sm text-ink font-sans leading-relaxed">{guidance.detail}</p>
      <p className="text-xs text-muted font-sans leading-relaxed">{guidance.hint}</p>

      {statusInfo?.ballchasing_url && (
        <a
          href={statusInfo.ballchasing_url}
          target="_blank"
          rel="noopener noreferrer"
          className="text-xs font-bold uppercase tracking-wider text-blue-ink hover:underline"
        >
          OPEN ON BALLCHASING ↗
        </a>
      )}

      <div className="flex flex-wrap items-center justify-center gap-2.5 pt-2">
        {guidance.canSearchBallchasing && (
          <button
            type="button"
            data-testid="replay-search-ballchasing-btn"
            onClick={onSearchBallchasing}
            className="px-4 py-2 t-bg-blue-slab bg-blue-slab text-white font-extrabold text-xs uppercase tracking-wider hover:opacity-90 t-radius cursor-pointer"
          >
            SEARCH BALLCHASING &amp; DOWNLOAD
          </button>
        )}

        {guidance.canRetry && (
          <button
            type="button"
            data-testid="replay-retry-btn"
            onClick={onRetry}
            className="px-4 py-2 t-bg-page bg-page border border-outline text-ink font-extrabold text-xs uppercase tracking-wider hover:border-ink hover:text-ink-strong t-radius cursor-pointer"
          >
            ⟳ RETRY
          </button>
        )}

        <button
          type="button"
          data-testid="replay-load-local-btn"
          onClick={onLoadLocal}
          className="px-4 py-2 t-bg-ink bg-ink text-page font-extrabold text-xs uppercase tracking-wider hover:bg-blue-ink t-radius cursor-pointer"
        >
          LOAD LOCAL .REPLAY / .RLBUNDLE
        </button>
      </div>

      <span className="text-[11px] text-faint uppercase tracking-wider pt-1">
        OR DRAG &amp; DROP A .REPLAY, .RLBUNDLE OR .JSON FILE ANYWHERE HERE
      </span>
    </div>
  </div>
);
