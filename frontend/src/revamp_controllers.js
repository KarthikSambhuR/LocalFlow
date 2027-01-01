import { openSpokenLanguagesModal } from './spoken_languages_modal.js';
import { showToast } from './ui_utils.js';

const LANG_LABELS = {
  en: 'English',
  ml: 'Malayalam',
  hi: 'Hindi',
  ta: 'Tamil',
  te: 'Telugu',
  kn: 'Kannada',
  mr: 'Marathi',
  bn: 'Bengali',
  gu: 'Gujarati',
  pa: 'Punjabi',
  ur: 'Urdu',
  es: 'Spanish',
  fr: 'French',
  de: 'German',
  it: 'Italian',
  pt: 'Portuguese',
  ru: 'Russian',
  ar: 'Arabic',
  'zh-Hans': 'Chinese',
  ja: 'Japanese',
  ko: 'Korean',
};

const MODE_LABELS = {
  fast: 'Fast',
  balanced: 'Balanced',
  quality: 'Max Quality',
};

const ACCENT_NAMES = {
  blue: 'Electric Blue',
  ember: 'Ember Orange',
  emerald: 'Emerald',
  violet: 'Violet',
  rose: 'Rose',
  mono: 'Monochrome',
};

function labelForCode(code) {
  return LANG_LABELS[code] || code.toUpperCase();
}

// ── 1. Customizable Accent Color (Default: Electric Blue) ──────────────────
export function setupAccentTheme() {
  const saved = localStorage.getItem('localflow_accent') || 'blue';
  document.documentElement.setAttribute('data-accent', saved);

  const container = document.getElementById('accentSwatches');
  if (!container) return;

  const swatches = container.querySelectorAll('.accent-swatch');
  const apply = (accent, announce = false) => {
    localStorage.setItem('localflow_accent', accent);
    document.documentElement.setAttribute('data-accent', accent);
    swatches.forEach(s => {
      const match = s.getAttribute('data-accent') === accent;
      s.classList.toggle('active', match);
      s.setAttribute('aria-checked', match ? 'true' : 'false');
    });
    if (announce) {
      showToast(`Accent set to ${ACCENT_NAMES[accent] || accent}`, 'success', 1600);
    }
  };

  apply(saved, false);

  swatches.forEach(s => {
    s.addEventListener('click', () => apply(s.getAttribute('data-accent'), true));
  });
}

// ── 2. Crisp 3px Left-Edge Gliding Sidebar Indicator ───────────────────────
export function updateSidebarIndicator(activeEl, animate = true) {
  const indicator = document.getElementById('sidebarActiveIndicator');
  const shell = document.getElementById('sidebarNavShell');
  if (!indicator || !shell || !activeEl) return;

  if (!animate) indicator.style.transition = 'none';

  const shellRect = shell.getBoundingClientRect();
  const itemRect = activeEl.getBoundingClientRect();
  const barHeight = 20;
  const top = Math.round((itemRect.top - shellRect.top) + (itemRect.height - barHeight) / 2);

  indicator.style.transform = `translateY(${top}px)`;
  indicator.style.height = `${barHeight}px`;
  indicator.style.opacity = '1';

  if (!animate) {
    requestAnimationFrame(() => {
      indicator.style.transition = '';
    });
  }
}

// ── 3. Shared Sync for Spoken Languages, Manglish & Performance Mode ───────
export async function refreshSpokenAndModeUI() {
  if (!window.go?.main?.SettingsApp) return;
  try {
    const cfg = await window.go.main.SettingsApp.GetConfig();
    const langs = Array.isArray(cfg.tinyasr_spoken_languages) && cfg.tinyasr_spoken_languages.length
      ? cfg.tinyasr_spoken_languages
      : ['en'];
    const mode = (cfg.performance_mode || 'balanced').toLowerCase();
    const manglishOn = Boolean(cfg.manglish_enabled);
    const speaksMalayalam = langs.includes('ml');

    const langText = langs.slice(0, 3).map(labelForCode).join(' · ')
      + (langs.length > 3 ? ` +${langs.length - 3}` : '');

    // Home topbar quiet controls
    const topbarLangLabel = document.getElementById('topbarLangLabel');
    if (topbarLangLabel) topbarLangLabel.textContent = langText;

    const topbarManglishBtn = document.getElementById('topbarManglishBtn');
    const topbarManglishLabel = document.getElementById('topbarManglishLabel');
    if (topbarManglishBtn && topbarManglishLabel) {
      topbarManglishBtn.style.display = speaksMalayalam ? 'inline-flex' : 'none';
      topbarManglishBtn.classList.toggle('active', manglishOn);
      topbarManglishLabel.textContent = manglishOn ? 'Manglish: On' : 'Manglish: Off';
    }

    // Settings summary text
    const settingsLangSummary = document.getElementById('settingsLangSummary');
    if (settingsLangSummary) {
      settingsLangSummary.textContent = (speaksMalayalam && manglishOn)
        ? `${langText} · Manglish`
        : langText;
    }

    // Hide Vocabulary "Manglish Style" tab when Malayalam is not selected
    const styleTabBtn = document.querySelector('#vocabTabStrip [data-vtab="style"]');
    if (styleTabBtn) {
      styleTabBtn.style.display = speaksMalayalam ? '' : 'none';
      if (!speaksMalayalam && styleTabBtn.classList.contains('active')) {
        const kwBtn = document.querySelector('#vocabTabStrip [data-vtab="keywords"]');
        kwBtn?.click();
      }
    }

    // Performance Mode inline selector
    document.querySelectorAll('#perfModeGrid .inline-seg-btn').forEach(btn => {
      const match = btn.getAttribute('data-mode') === mode;
      btn.classList.toggle('active', match);
      btn.setAttribute('aria-checked', match ? 'true' : 'false');
    });
  } catch (err) {
    console.error('Failed to sync UI state:', err);
  }
}

export function setupHomeTopbar() {
  const langBtn = document.getElementById('topbarLangBtn');
  const manglishBtn = document.getElementById('topbarManglishBtn');

  if (langBtn) {
    langBtn.addEventListener('click', async () => {
      let current = ['en'];
      try {
        const cfg = await window.go.main.SettingsApp.GetConfig();
        if (Array.isArray(cfg.tinyasr_spoken_languages) && cfg.tinyasr_spoken_languages.length) {
          current = cfg.tinyasr_spoken_languages;
        }
      } catch (_) {}
      openSpokenLanguagesModal({
        initialSelected: current,
        allowCancel: true,
        onSaved: (updated) => {
          refreshSpokenAndModeUI();
          window.dispatchEvent(new CustomEvent('localflow:spoken-languages-updated', { detail: updated }));
        },
      });
    });
  }

  if (manglishBtn) {
    manglishBtn.addEventListener('click', async () => {
      if (!window.go?.main?.SettingsApp) return;
      try {
        const cfg = await window.go.main.SettingsApp.GetConfig();
        const next = !Boolean(cfg.manglish_enabled);
        await window.go.main.SettingsApp.SetManglishEnabled(next);
        await refreshSpokenAndModeUI();
        showToast(next ? 'Manglish output enabled' : 'Malayalam script output enabled', 'success', 1600);
      } catch (err) {
        showToast('Failed to toggle Manglish: ' + err, 'error');
      }
    });
  }

  window.addEventListener('localflow:spoken-languages-updated', () => {
    refreshSpokenAndModeUI();
  });

  refreshSpokenAndModeUI();
}

// ── 4. Hardware Auto-Tuning, Performance Selector & Advanced Drill-Down ────
export async function setupPerformanceAndSettingsNav(switchSection) {
  const specsEl = document.getElementById('hwProfileSpecs');
  const grid = document.getElementById('perfModeGrid');
  const changeLangsBtn = document.getElementById('settingsChangeLangsBtn');
  const openAdvancedBtn = document.getElementById('openAdvancedSettingsBtn');
  const advancedBackBtn = document.getElementById('advancedBackBtn');

  if (window.go?.main?.SettingsApp?.GetHardwareProfile) {
    try {
      const hw = await window.go.main.SettingsApp.GetHardwareProfile();
      const summary = hw.summary || `${hw.cpu_cores}-core CPU · ${hw.ram_gb} GB RAM`;
      const rec = MODE_LABELS[hw.recommended_mode] || 'Balanced';
      if (specsEl) specsEl.textContent = `Auto-tuned for ${summary} (${rec} recommended)`;
    } catch (err) {
      if (specsEl) specsEl.textContent = 'Automatically tuned for your PC';
      console.error('GetHardwareProfile failed:', err);
    }
  } else if (specsEl) {
    specsEl.textContent = 'Automatically tuned for your PC';
  }

  if (grid) {
    grid.querySelectorAll('.inline-seg-btn').forEach(btn => {
      btn.addEventListener('click', async () => {
        const mode = btn.getAttribute('data-mode');
        if (!window.go?.main?.SettingsApp?.SetPerformanceMode) return;
        try {
          const updated = await window.go.main.SettingsApp.SetPerformanceMode(mode);
          const llmToggle = document.getElementById('llmEnabledToggle');
          if (llmToggle) {
            llmToggle.checked = Boolean(updated.llm_enabled);
            llmToggle.dispatchEvent(new Event('change'));
          }
          const cpuBtn = document.getElementById('engineCpuBtn');
          const vulkanBtn = document.getElementById('engineVulkanBtn');
          if (cpuBtn && vulkanBtn) {
            const isVulkan = updated.processing_engine === 'vulkan';
            cpuBtn.classList.toggle('active', !isVulkan);
            vulkanBtn.classList.toggle('active', isVulkan);
          }
          await refreshSpokenAndModeUI();
          showToast(`Performance set to ${MODE_LABELS[mode] || mode}`, 'success', 1800);
        } catch (err) {
          showToast('Failed to update performance mode: ' + err, 'error');
        }
      });
    });
  }

  if (changeLangsBtn) {
    changeLangsBtn.addEventListener('click', async () => {
      let current = ['en'];
      try {
        const cfg = await window.go.main.SettingsApp.GetConfig();
        if (Array.isArray(cfg.tinyasr_spoken_languages) && cfg.tinyasr_spoken_languages.length) {
          current = cfg.tinyasr_spoken_languages;
        }
      } catch (_) {}
      openSpokenLanguagesModal({
        initialSelected: current,
        allowCancel: true,
        onSaved: (updated) => {
          refreshSpokenAndModeUI();
          window.dispatchEvent(new CustomEvent('localflow:spoken-languages-updated', { detail: updated }));
        },
      });
    });
  }

  openAdvancedBtn?.addEventListener('click', () => switchSection('advanced'));
  advancedBackBtn?.addEventListener('click', () => switchSection('settings'));

  await refreshSpokenAndModeUI();
}

// ── 5. Meetings Hub Gear Popover ───────────────────────────────────────────
export function setupMeetingsGearPopover() {
  const wrap = document.getElementById('meetingGearWrap');
  const btn = document.getElementById('meetingGearBtn');
  if (!wrap || !btn) return;

  btn.addEventListener('click', (e) => {
    e.stopPropagation();
    wrap.classList.toggle('open');
  });

  wrap.addEventListener('click', (e) => {
    e.stopPropagation();
  });

  document.addEventListener('click', () => {
    wrap.classList.remove('open');
  });

  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') wrap.classList.remove('open');
  });
}

// ── 6. Vocabulary Full-Width Underline Tabs ────────────────────────────────
export function setupVocabularyStrip(onTabSelect) {
  const strip = document.getElementById('vocabTabStrip');
  if (!strip) return;

  const buttons = strip.querySelectorAll('.vocab-tab-btn');
  const panels = document.querySelectorAll('#sec-vocabulary .vocab-panel');

  const activate = (key) => {
    buttons.forEach(b => {
      const match = b.getAttribute('data-vtab') === key;
      b.classList.toggle('active', match);
      b.setAttribute('aria-selected', match ? 'true' : 'false');
    });
    panels.forEach(p => {
      p.classList.toggle('active', p.id === `vpanel-${key}`);
    });
    if (typeof onTabSelect === 'function') onTabSelect(key);
  };

  buttons.forEach(b => {
    b.addEventListener('click', () => activate(b.getAttribute('data-vtab')));
  });

  return { activate };
}
