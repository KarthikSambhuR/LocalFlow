import { BAR_COUNT } from './constants.js';

export const SPECTRUM_COUNT = 23;

export function mountPillDom() {
  const root = document.getElementById('root');

  const moduleNode = document.createElement('div');
  moduleNode.className = 'module style-bars';
  moduleNode.id = 'module';

  const processingOrb = document.createElement('canvas');
  processingOrb.className = 'processing-orb-canvas';
  processingOrb.setAttribute('role', 'img');
  processingOrb.setAttribute('aria-label', 'Thinking…');
  moduleNode.appendChild(processingOrb);

  // 1. Classic 9-bar visualizer
  const visualizer = document.createElement('div');
  visualizer.className = 'visualizer';
  const bars = [];
  for (let i = 0; i < BAR_COUNT; i++) {
    const bar = document.createElement('div');
    bar.className = 'bar idle';
    visualizer.appendChild(bar);
    bars.push(bar);
  }
  moduleNode.appendChild(visualizer);

  // 2. Dense fine-line spectrum visualizer (23 thin bars)
  const spectrumViz = document.createElement('div');
  spectrumViz.className = 'spectrum-visualizer';
  const spectrumBars = [];
  for (let i = 0; i < SPECTRUM_COUNT; i++) {
    const bar = document.createElement('div');
    bar.className = 'spectrum-bar';
    spectrumViz.appendChild(bar);
    spectrumBars.push(bar);
  }
  moduleNode.appendChild(spectrumViz);

  // 3. Smooth sine-wave SVG visualizer
  const waveWrap = document.createElement('div');
  waveWrap.className = 'wave-visualizer';
  waveWrap.innerHTML = `
    <svg viewBox="0 0 80 28" width="80" height="28" fill="none">
      <path class="wave-path" d="M 2 14 Q 40 14 78 14" stroke="#ffffff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/>
    </svg>
  `;
  const wavePath = waveWrap.querySelector('.wave-path');
  moduleNode.appendChild(waveWrap);

  // 4. Thinking Orb visualizer (listening while recording, solving while processing)
  const bubbleViz = document.createElement('div');
  bubbleViz.className = 'bubble-visualizer';
  const bubbleCanvas = document.createElement('canvas');
  bubbleCanvas.className = 'bubble-orb-canvas';
  bubbleCanvas.setAttribute('role', 'img');
  bubbleCanvas.setAttribute('aria-label', 'Thinking orb visualizer');
  bubbleViz.appendChild(bubbleCanvas);
  moduleNode.appendChild(bubbleViz);

  // 5. On-demand language pack download progress bar
  const downloadWrap = document.createElement('div');
  downloadWrap.className = 'pill-download';
  downloadWrap.setAttribute('aria-label', 'Downloading language pack');
  downloadWrap.innerHTML = `
    <div class="pill-download-header">
      <span class="pill-download-label">Downloading…</span>
      <span class="pill-download-pct">0%</span>
    </div>
    <div class="pill-download-track">
      <div class="pill-download-fill"></div>
    </div>
  `;
  const downloadLabel = downloadWrap.querySelector('.pill-download-label');
  const downloadPct = downloadWrap.querySelector('.pill-download-pct');
  const downloadFill = downloadWrap.querySelector('.pill-download-fill');
  moduleNode.appendChild(downloadWrap);

  root.appendChild(moduleNode);

  const previewPill = document.createElement('div');
  previewPill.className = 'live-preview-pill';
  previewPill.id = 'livePreviewPill';
  const previewText = document.createElement('span');
  previewText.className = 'live-preview-text';
  previewPill.appendChild(previewText);
  root.appendChild(previewPill);

  return {
    moduleNode,
    bars,
    spectrumBars,
    wavePath,
    bubbleCanvas,
    processingOrb,
    previewPill,
    previewText,
    downloadLabel,
    downloadPct,
    downloadFill,
  };
}
