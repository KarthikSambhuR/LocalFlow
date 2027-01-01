import { showToast } from './ui_utils.js';

// Complete TinyASR 75-language catalog with native script labels & popular quick-picks
const POPULAR_CODES = ['en', 'ml', 'hi', 'ta', 'te', 'kn', 'es', 'fr', 'de', 'ar', 'zh-Hans', 'ja'];

const SPOKEN_LANGUAGE_CATALOG = [
  { code: 'en', name: 'English', native: 'English' },
  { code: 'ml', name: 'Malayalam', native: 'മലയാളം' },
  { code: 'hi', name: 'Hindi', native: 'हिन्दी' },
  { code: 'ta', name: 'Tamil', native: 'தமிழ்' },
  { code: 'te', name: 'Telugu', native: 'తెలుగు' },
  { code: 'kn', name: 'Kannada', native: 'ಕನ್ನಡ' },
  { code: 'mr', name: 'Marathi', native: 'मराठी' },
  { code: 'bn', name: 'Bengali', native: 'বাংলা' },
  { code: 'gu', name: 'Gujarati', native: 'ગુજરાતી' },
  { code: 'pa', name: 'Punjabi', native: 'ਪੰਜਾਬੀ' },
  { code: 'ur', name: 'Urdu', native: 'اردو' },
  { code: 'or', name: 'Odia', native: 'ଓଡ଼ିଆ' },
  { code: 'as', name: 'Assamese', native: 'অসমীয়া' },
  { code: 'si', name: 'Sinhala', native: 'සිංහල' },
  { code: 'es', name: 'Spanish', native: 'Español' },
  { code: 'fr', name: 'French', native: 'Français' },
  { code: 'de', name: 'German', native: 'Deutsch' },
  { code: 'it', name: 'Italian', native: 'Italiano' },
  { code: 'pt', name: 'Portuguese', native: 'Português' },
  { code: 'ru', name: 'Russian', native: 'Русский' },
  { code: 'uk', name: 'Ukrainian', native: 'Українська' },
  { code: 'ar', name: 'Arabic', native: 'العربية' },
  { code: 'zh-Hans', name: 'Chinese (Simplified)', native: '简体中文' },
  { code: 'zh-Hant', name: 'Chinese (Traditional)', native: '繁體中文' },
  { code: 'yue', name: 'Cantonese', native: '粵語' },
  { code: 'ja', name: 'Japanese', native: '日本語' },
  { code: 'ko', name: 'Korean', native: '한국어' },
  { code: 'vi', name: 'Vietnamese', native: 'Tiếng Việt' },
  { code: 'th', name: 'Thai', native: 'ไทย' },
  { code: 'id', name: 'Indonesian', native: 'Bahasa Indonesia' },
  { code: 'ms', name: 'Malay', native: 'Bahasa Melayu' },
  { code: 'tr', name: 'Turkish', native: 'Türkçe' },
  { code: 'fa', name: 'Persian', native: 'فارسی' },
  { code: 'he', name: 'Hebrew', native: 'עברית' },
  { code: 'nl', name: 'Dutch', native: 'Nederlands' },
  { code: 'pl', name: 'Polish', native: 'Polski' },
  { code: 'sv', name: 'Swedish', native: 'Svenska' },
  { code: 'no-Bokmål', name: 'Norwegian', native: 'Norsk' },
  { code: 'da', name: 'Danish', native: 'Dansk' },
  { code: 'fi', name: 'Finnish', native: 'Suomi' },
  { code: 'cs', name: 'Czech', native: 'Čeština' },
  { code: 'sk', name: 'Slovak', native: 'Slovenčina' },
  { code: 'hu', name: 'Hungarian', native: 'Magyar' },
  { code: 'ro', name: 'Romanian', native: 'Română' },
  { code: 'el', name: 'Greek', native: 'Ελληνικά' },
  { code: 'bg', name: 'Bulgarian', native: 'Български' },
  { code: 'hr', name: 'Croatian', native: 'Hrvatski' },
  { code: 'sr', name: 'Serbian', native: 'Српски' },
  { code: 'sl', name: 'Slovenian', native: 'Slovenščina' },
  { code: 'bs', name: 'Bosnian', native: 'Bosanski' },
  { code: 'mk', name: 'Macedonian', native: 'Македонски' },
  { code: 'sq', name: 'Albanian', native: 'Shqip' },
  { code: 'af', name: 'Afrikaans', native: 'Afrikaans' },
  { code: 'is', name: 'Icelandic', native: 'Íslenska' },
  { code: 'et', name: 'Estonian', native: 'Eesti' },
  { code: 'lv', name: 'Latvian', native: 'Latviešu' },
  { code: 'lt', name: 'Lithuanian', native: 'Lietuvių' },
  { code: 'be', name: 'Belarusian', native: 'Беларуская' },
  { code: 'az', name: 'Azerbaijani', native: 'Azərbaycanca' },
  { code: 'ka', name: 'Georgian', native: 'ქართული' },
  { code: 'hy', name: 'Armenian', native: 'Հայերեն' },
  { code: 'kk', name: 'Kazakh', native: 'Қазақша' },
  { code: 'ky', name: 'Kyrgyz', native: 'Кыргызча' },
  { code: 'uz-Latn', name: 'Uzbek', native: 'Oʻzbekcha' },
  { code: 'tg', name: 'Tajik', native: 'Тоҷикӣ' },
  { code: 'tk', name: 'Turkmen', native: 'Türkmençe' },
  { code: 'tt', name: 'Tatar', native: 'Татарча' },
  { code: 'ba', name: 'Bashkir', native: 'Башҡортса' },
  { code: 'mn', name: 'Mongolian', native: 'Монгол' },
  { code: 'am', name: 'Amharic', native: 'አማርኛ' },
  { code: 'my', name: 'Burmese', native: 'မြန်မာ' },
  { code: 'km', name: 'Khmer', native: 'ខ្មែរ' },
  { code: 'lo', name: 'Lao', native: 'ລາວ' },
  { code: 'ku-Kurmanji', name: 'Kurdish (Kurmanji)', native: 'Kurmancî' },
  { code: 'ku-Sorani', name: 'Kurdish (Sorani)', native: 'سۆرانی' }
];

const LANG_BY_CODE = Object.fromEntries(SPOKEN_LANGUAGE_CATALOG.map(l => [l.code, l]));

function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

let activeModalEl = null;

/**
 * Opens the clean, minimal Spoken Languages picker modal with tactile micro-interactions.
 * @param {object} opts
 * @param {string[]} [opts.initialSelected] - pre-selected language codes
 * @param {boolean} [opts.allowCancel=true] - whether user can dismiss without saving
 * @param {function} [opts.onSaved] - callback(updatedCodes) after saving
 */
export function openSpokenLanguagesModal(opts = {}) {
  if (activeModalEl) return;

  const allowCancel = opts.allowCancel !== false;
  const selected = new Set(
    Array.isArray(opts.initialSelected) && opts.initialSelected.length > 0
      ? opts.initialSelected
      : ['en', 'ml']
  );

  const overlay = document.createElement('div');
  overlay.className = 'slm-overlay';
  overlay.setAttribute('role', 'dialog');
  overlay.setAttribute('aria-modal', 'true');
  overlay.setAttribute('aria-label', 'Which languages do you speak?');

  overlay.innerHTML = `
    <div class="slm-card">
      <div class="slm-header">
        <div class="slm-title-row">
          <div>
            <h2 class="slm-title">Languages you speak</h2>
            <p class="slm-subtitle">LocalFlow only detects and downloads packs for the languages you choose.</p>
          </div>
        </div>
        ${allowCancel ? `
          <button type="button" class="slm-close-btn" aria-label="Close">
            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">
              <path d="M18 6L6 18M6 6l12 12"/>
            </svg>
          </button>
        ` : ''}
      </div>

      <div class="slm-selected-bar">
        <div class="slm-chips" id="slmSelectedChips"></div>
        <div class="slm-status-pill" id="slmStatusPill"></div>
      </div>

      <div class="slm-search-wrap">
        <svg class="slm-search-icon" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <circle cx="11" cy="11" r="8"/><path d="M21 21l-4.35-4.35"/>
        </svg>
        <input type="text" class="slm-search-input" id="slmSearchInput" placeholder="Search 75 languages… (press /)" autocomplete="off" spellcheck="false" />
        <button type="button" class="slm-search-clear" id="slmSearchClear" aria-label="Clear search">&times;</button>
      </div>

      <div class="slm-grid-scroll" id="slmGridScroll"></div>

      <div class="slm-manglish-row" id="slmManglishRow" style="display: none;">
        <div class="slm-manglish-text">
          <span class="slm-manglish-title">Manglish Output</span>
          <span class="slm-manglish-desc">Write Malayalam speech naturally in English letters</span>
        </div>
        <label class="toggle-switch">
          <input type="checkbox" id="slmManglishToggle" />
          <span class="toggle-track"></span>
        </label>
      </div>

      <div class="slm-footer">
        <span class="slm-count" id="slmCountLabel"></span>
        <div class="slm-footer-actions">
          ${allowCancel ? `<button type="button" class="slm-btn slm-btn-ghost" id="slmCancelBtn">Cancel</button>` : ''}
          <button type="button" class="slm-btn slm-btn-primary" id="slmSaveBtn">
            <span class="slm-btn-label">Save Languages</span>
          </button>
        </div>
      </div>
    </div>
  `;

  document.body.appendChild(overlay);
  activeModalEl = overlay;

  const card = overlay.querySelector('.slm-card');
  const chipsEl = overlay.querySelector('#slmSelectedChips');
  const statusEl = overlay.querySelector('#slmStatusPill');
  const searchInput = overlay.querySelector('#slmSearchInput');
  const searchClear = overlay.querySelector('#slmSearchClear');
  const gridScroll = overlay.querySelector('#slmGridScroll');
  const countLabel = overlay.querySelector('#slmCountLabel');
  const saveBtn = overlay.querySelector('#slmSaveBtn');
  const cancelBtn = overlay.querySelector('#slmCancelBtn');
  const closeBtn = overlay.querySelector('.slm-close-btn');
  const manglishRow = overlay.querySelector('#slmManglishRow');
  const manglishToggle = overlay.querySelector('#slmManglishToggle');

  if (manglishToggle && window.go?.main?.SettingsApp?.GetConfig) {
    window.go.main.SettingsApp.GetConfig()
      .then(cfg => {
        if (cfg) manglishToggle.checked = Boolean(cfg.manglish_enabled);
      })
      .catch(() => {});
  }

  let query = '';
  let saving = false;

  function renderSelectedBar() {
    const arr = Array.from(selected);
    if (manglishRow) {
      manglishRow.style.display = selected.has('ml') ? 'flex' : 'none';
    }
    if (arr.length === 0) {
      chipsEl.innerHTML = `<span class="slm-empty-chips">Select at least one language below</span>`;
      statusEl.textContent = '';
      countLabel.textContent = '0 selected';
      return;
    }

    chipsEl.innerHTML = arr.map(code => {
      const info = LANG_BY_CODE[code] || { name: code };
      return `
        <button type="button" class="slm-chip" data-code="${escapeHtml(code)}" title="Remove ${escapeHtml(info.name)}">
          <span>${escapeHtml(info.name)}</span>
          <span class="slm-chip-x" aria-hidden="true">&times;</span>
        </button>
      `;
    }).join('');

    chipsEl.querySelectorAll('.slm-chip').forEach(btn => {
      btn.addEventListener('click', () => {
        const code = btn.getAttribute('data-code');
        btn.classList.add('slm-chip-leaving');
        setTimeout(() => {
          selected.delete(code);
          renderSelectedBar();
          syncTileStates();
        }, 120);
      });
    });

    const hasEN = selected.has('en');
    const hasML = selected.has('ml');
    if (arr.length === 1) {
      const name = LANG_BY_CODE[arr[0]]?.name || arr[0];
      statusEl.textContent = `Locked to ${name}`;
    } else if (hasEN && hasML) {
      statusEl.textContent = `Auto-detect with English & Malayalam code-mixing`;
    } else {
      statusEl.textContent = `Auto-detect among ${arr.length} selected languages`;
    }

    countLabel.textContent = `${arr.length} ${arr.length === 1 ? 'language' : 'languages'} selected`;
  }

  function makeTileHtml(item, idx) {
    const isSel = selected.has(item.code);
    const delay = Math.min(idx * 12, 160);
    return `
      <button type="button" class="slm-tile ${isSel ? 'selected' : ''}" data-code="${escapeHtml(item.code)}" style="--stagger: ${delay}ms">
        <div class="slm-tile-text">
          <span class="slm-tile-name">${escapeHtml(item.name)}</span>
          <span class="slm-tile-native">${escapeHtml(item.native)}</span>
        </div>
        <span class="slm-tile-check" aria-hidden="true">
          <svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
            <path class="slm-check-path" d="M3.2 8.4l3.1 3.1 6.5-6.8"/>
          </svg>
        </span>
      </button>
    `;
  }

  function syncTileStates() {
    gridScroll.querySelectorAll('.slm-tile').forEach(tile => {
      const code = tile.getAttribute('data-code');
      tile.classList.toggle('selected', selected.has(code));
    });
  }

  function renderGrid() {
    const q = query.trim().toLowerCase();
    searchClear.classList.toggle('visible', q.length > 0);

    if (q) {
      const matches = SPOKEN_LANGUAGE_CATALOG.filter(
        l => l.name.toLowerCase().includes(q) || l.native.toLowerCase().includes(q) || l.code.toLowerCase().includes(q)
      );
      if (matches.length === 0) {
        gridScroll.innerHTML = `<div class="slm-no-results">No languages matching “${escapeHtml(query)}”</div>`;
        return;
      }
      gridScroll.innerHTML = `
        <div class="slm-section-label">Matches (${matches.length})</div>
        <div class="slm-grid">${matches.map((m, i) => makeTileHtml(m, i)).join('')}</div>
      `;
    } else {
      const popular = POPULAR_CODES.map(c => LANG_BY_CODE[c]).filter(Boolean);
      const popSet = new Set(POPULAR_CODES);
      const rest = SPOKEN_LANGUAGE_CATALOG.filter(l => !popSet.has(l.code));
      gridScroll.innerHTML = `
        <div class="slm-section-label">Popular</div>
        <div class="slm-grid">${popular.map((m, i) => makeTileHtml(m, i)).join('')}</div>
        <div class="slm-section-label" style="margin-top: 16px;">All Languages</div>
        <div class="slm-grid">${rest.map((m, i) => makeTileHtml(m, i)).join('')}</div>
      `;
    }

    gridScroll.querySelectorAll('.slm-tile').forEach(tile => {
      tile.addEventListener('click', () => {
        const code = tile.getAttribute('data-code');
        if (selected.has(code)) {
          selected.delete(code);
          tile.classList.remove('selected');
        } else {
          selected.add(code);
          tile.classList.add('selected', 'slm-tile-pop');
          setTimeout(() => tile.classList.remove('slm-tile-pop'), 260);
        }
        renderSelectedBar();
      });
    });
  }

  function closeModal() {
    if (!activeModalEl) return;
    document.removeEventListener('keydown', onKeyDown);
    overlay.classList.remove('active');
    setTimeout(() => {
      overlay.remove();
      if (activeModalEl === overlay) activeModalEl = null;
    }, 220);
  }

  async function handleSave() {
    if (saving) return;
    const langs = Array.from(selected);
    if (langs.length === 0) {
      card.classList.remove('slm-shake');
      void card.offsetWidth;
      card.classList.add('slm-shake');
      showToast('Please pick at least one language you speak', 'error', 2000);
      return;
    }
    saving = true;
    saveBtn.disabled = true;
    saveBtn.innerHTML = `<span class="slm-spinner"></span><span>Saving…</span>`;
    try {
      let updated = langs;
      if (window.go?.main?.SettingsApp?.SetTinyASRSpokenLanguages) {
        updated = await window.go.main.SettingsApp.SetTinyASRSpokenLanguages(langs);
      }
      if (manglishToggle && window.go?.main?.SettingsApp?.SetManglishEnabled) {
        await window.go.main.SettingsApp.SetManglishEnabled(selected.has('ml') ? manglishToggle.checked : false);
      }
      saveBtn.classList.add('slm-btn-saved');
      saveBtn.innerHTML = `
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
          <path d="M3 8.5l3.2 3.2L13 4.8"/>
        </svg>
        <span>Saved</span>
      `;
      if (typeof opts.onSaved === 'function') {
        opts.onSaved(updated || langs);
      }
      setTimeout(closeModal, 360);
    } catch (err) {
      saving = false;
      saveBtn.disabled = false;
      saveBtn.innerHTML = `<span class="slm-btn-label">Save Languages</span>`;
      showToast('Failed to save languages: ' + err, 'error', 2600);
    }
  }

  function onKeyDown(e) {
    if (e.key === 'Escape' && allowCancel) {
      e.preventDefault();
      closeModal();
    } else if (e.key === '/' && document.activeElement !== searchInput) {
      e.preventDefault();
      searchInput.focus();
    } else if (e.key === 'Enter' && (e.ctrlKey || e.metaKey || document.activeElement !== searchInput)) {
      if (selected.size > 0 && document.activeElement?.tagName !== 'BUTTON') {
        e.preventDefault();
        handleSave();
      }
    }
  }

  searchInput.addEventListener('input', () => {
    query = searchInput.value;
    renderGrid();
  });
  searchClear.addEventListener('click', () => {
    query = '';
    searchInput.value = '';
    renderGrid();
    searchInput.focus();
  });
  saveBtn.addEventListener('click', handleSave);
  cancelBtn?.addEventListener('click', closeModal);
  closeBtn?.addEventListener('click', closeModal);
  overlay.addEventListener('click', (e) => {
    if (e.target === overlay && allowCancel) closeModal();
  });
  document.addEventListener('keydown', onKeyDown);

  renderSelectedBar();
  renderGrid();
  requestAnimationFrame(() => overlay.classList.add('active'));
}

/**
 * Called on app load: automatically prompts both first-time users and users updating from
 * an older version whenever TinyASR spoken languages haven't been explicitly confirmed yet.
 * Waits cleanly if the first-run onboarding screen is currently active.
 */
export async function setupSpokenLanguagesPrompt() {
  if (!window.go?.main?.SettingsApp?.GetConfig) return;
  try {
    const cfg = await window.go.main.SettingsApp.GetConfig();
    if (cfg?.tinyasr_spoken_languages_configured) return;

    const launch = () => {
      const initial = Array.isArray(cfg?.tinyasr_spoken_languages) && cfg.tinyasr_spoken_languages.length > 0
        ? cfg.tinyasr_spoken_languages
        : ['en', 'ml'];
      openSpokenLanguagesModal({
        initialSelected: initial,
        allowCancel: false,
        onSaved: (langs) => {
          const names = langs.map(c => LANG_BY_CODE[c]?.name || c).join(', ');
          showToast(`Spoken languages saved: ${names}`, 'success', 2600);
          window.dispatchEvent(new CustomEvent('localflow:spoken-languages-updated', { detail: langs }));
        }
      });
    };

    const onboarding = document.getElementById('onboardingOverlay');
    if (onboarding && onboarding.classList.contains('active')) {
      const obs = new MutationObserver(() => {
        if (!onboarding.classList.contains('active')) {
          obs.disconnect();
          setTimeout(launch, 300);
        }
      });
      obs.observe(onboarding, { attributes: true, attributeFilter: ['class'] });
    } else {
      setTimeout(launch, 350);
    }
  } catch (err) {
    console.error('[SpokenLanguages] Init check failed:', err);
  }
}
