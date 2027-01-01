import { MODE_FRAMES, paintFrame, resolvePreset } from 'thinking-orbs/engine';
import { state } from './state.js';
import { loadDashboard, showCustomConfirm } from './dashboard.js';
import { escapeHtml, showToast } from './ui_utils.js';
import { openSpokenLanguagesModal } from './spoken_languages_modal.js';
import openaiLogo from './assets/images/openai-logo.png';
import ai4bharatLogo from './assets/images/ai4bharat-logo.png';
import sarvamLogo from './assets/images/sarvam-logo.jpg';
import superwhisperLogo from './assets/images/superwhisper-logo.png';
import qwenLogo from './assets/images/qwen-logo.png';
import hfLogo from './assets/images/hf-logo.png';
import cactusLogo from './assets/images/cactus-logo.jpeg';
import nvidiaLogo from './assets/images/nvidia-logo.png';
import moondreamLogo from './assets/images/moondream-logo.png';
import bodhanLogo from './assets/images/bodhan-logo.png';


export function renderOrbPreview() {
  const orbPreview = document.getElementById('pillPreviewOrbCanvas');
  if (!orbPreview) return;
  const size = 26;
  const dpr = Math.min(2, window.devicePixelRatio || 1);
  orbPreview.width = Math.round(size * dpr);
  orbPreview.height = Math.round(size * dpr);
  const ctx = orbPreview.getContext('2d');
  if (!ctx) return;
  const dark = document.documentElement.getAttribute('data-theme') !== 'light';
  const preset = resolvePreset('composing', 20);
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, size, size);
  paintFrame(ctx, MODE_FRAMES[preset.mode](size, 0.6, preset.opts), dark);
}

export async function setupPillStylePicker() {
  const picker = document.getElementById('pillStylePicker');
  if (!picker) return;

  renderOrbPreview();

  const cards = picker.querySelectorAll('.pill-style-card');
  const setActive = (style) => {
    cards.forEach(c => {
      const isMatch = c.getAttribute('data-style') === style;
      c.classList.toggle('active', isMatch);
      c.setAttribute('aria-pressed', isMatch ? 'true' : 'false');
    });
  };

  if (window.go?.main?.SettingsApp) {
    try {
      const cfg = await window.go.main.SettingsApp.GetConfig();
      setActive(cfg.pill_style || 'bars');
    } catch (_) {}
  }

  cards.forEach(card => {
    card.onclick = async () => {
      const style = card.getAttribute('data-style');
      setActive(style);
      if (window.go?.main?.SettingsApp?.SetPillStyle) {
        try {
          await window.go.main.SettingsApp.SetPillStyle(style);
          showToast(`Overlay style set to ${card.querySelector('.pill-style-name')?.textContent || style}`, 'success', 2000);
        } catch (err) {
          showToast('Failed to save overlay style: ' + err, 'error');
        }
      }
    };
  });
}

export async function setupAmp() {
  const slider = document.getElementById('ampSlider');
  const disp   = document.getElementById('ampValue');
  const toggle = document.getElementById('boostToggle');
  const duckToggle = document.getElementById('audioDuckingToggle');
  if (!slider) return;

  // Load current values from shared config file
  const cfg = window.go?.main?.SettingsApp
    ? await window.go.main.SettingsApp.GetConfig()
    : null;

  const initGain = cfg ? cfg.input_boost_gain : 1.0;
  const initEnabled = cfg ? cfg.input_boost_enabled : false;

  slider.value = initGain;
  state.currentAmp = initGain;
  disp.textContent = initGain.toFixed(1) + 'x';
  if (toggle) toggle.checked = initEnabled;
  if (duckToggle) {
    duckToggle.checked = Boolean(cfg && cfg.audio_ducking_enabled);
    duckToggle.addEventListener('change', () => {
      if (window.go?.main?.SettingsApp) {
        window.go.main.SettingsApp.SetAudioDucking(duckToggle.checked);
      }
    });
  }

  const persist = () => {
    if (window.go?.main?.SettingsApp) {
      window.go.main.SettingsApp.SetInputBoost(
        toggle ? toggle.checked : false,
        state.currentAmp
      );
    }
  };

  slider.addEventListener('input', (e) => {
    state.currentAmp = parseFloat(e.target.value);
    disp.textContent = state.currentAmp.toFixed(1) + 'x';
    if (state.gainNode) {
      state.gainNode.gain.setTargetAtTime(state.currentAmp, state.audioCtx.currentTime, 0.1);
    }
    persist();
  });

  if (toggle) {
    toggle.addEventListener('change', persist);
  }
}

export async function setupLLM() {
  const toggle = document.getElementById('llmEnabledToggle');
  const modeSelection = document.getElementById('llmModeSelection');
  const toneSelection = document.getElementById('llmToneSelection');
  const contextSizeSelection = document.getElementById('llmContextSizeSelection');
  if (!toggle) return;

  const modeOptions = Array.from(document.querySelectorAll('#llmModeOptions .llm-choice'));
  const toneOptions = Array.from(document.querySelectorAll('#llmToneOptions .llm-choice'));

  // Load current values from shared config file
  const cfg = window.go?.main?.SettingsApp
    ? await window.go.main.SettingsApp.GetConfig()
    : null;

  const thinkingToggle = document.getElementById('llmThinkingToggle');
  const manglishToggle = document.getElementById('llmManglishToggle');
  const phoneticDictToggle = document.getElementById('phoneticDictToggle');
  const appContextToggle = document.getElementById('appContextToggle');
  const livePreviewToggle = document.getElementById('livePreviewToggle');

  const updateSubsettingsVisibility = async () => {
    const show = toggle.checked;
    const currentCfg = window.go?.main?.SettingsApp
      ? await window.go.main.SettingsApp.GetConfig()
      : null;
    const activeModel = currentCfg ? currentCfg.active_model : '';
    const isConformer = activeModel === 'indicconformer.int8.onnx' || activeModel === 'indicconformer.fp32.onnx';
    const activeLLM = currentCfg ? currentCfg.llm_active_model : '';
    const isSarvam = activeLLM === 'sarvam-1-Q4_K_M.gguf';
    const showManglish = show && isConformer && !isSarvam;

    document.querySelectorAll('.llm-choice-setting').forEach(el => {
      if (el.id === 'llmManglishSelection') {
        el.classList.toggle('visible', showManglish);
      } else {
        el.classList.toggle('visible', show);
      }
    });

  };

  const setActiveOption = (options, value) => {
    options.forEach(option => {
      const active = option.dataset.value === value;
      option.classList.toggle('active', active);
      option.setAttribute('aria-pressed', active ? 'true' : 'false');
    });
  };

  if (cfg) {
    toggle.checked = cfg.llm_enabled || false;
    setActiveOption(modeOptions, cfg.llm_refinement_mode || 'low');
    setActiveOption(toneOptions, cfg.llm_tone || 'auto');
    if (thinkingToggle) {
      thinkingToggle.checked = cfg.llm_enable_thinking || false;
    }
    if (manglishToggle) {
      manglishToggle.checked = cfg.manglish_enabled || false;
    }
    if (phoneticDictToggle) {
      phoneticDictToggle.checked = cfg.phonetic_dict_enabled !== false;
    }
    if (appContextToggle) {
      appContextToggle.checked = cfg.app_context_enabled !== false;
    }
    if (livePreviewToggle) {
      livePreviewToggle.checked = cfg.live_preview_enabled !== false;
    }
  }

  await updateSubsettingsVisibility();

  toggle.addEventListener('change', async () => {
    await updateSubsettingsVisibility();
    if (window.go?.main?.SettingsApp) {
      window.go.main.SettingsApp.SetLLMEnabled(toggle.checked);
    }
  });

  if (thinkingToggle) {
    thinkingToggle.addEventListener('change', () => {
      if (window.go?.main?.SettingsApp) {
        window.go.main.SettingsApp.SetLLMEnableThinking(thinkingToggle.checked);
      }
    });
  }

  if (manglishToggle) {
    manglishToggle.addEventListener('change', () => {
      if (window.go?.main?.SettingsApp) {
        window.go.main.SettingsApp.SetManglishEnabled(manglishToggle.checked);
      }
    });
  }

  if (phoneticDictToggle) {
    phoneticDictToggle.addEventListener('change', () => {
      if (window.go?.main?.SettingsApp) {
        window.go.main.SettingsApp.SetPhoneticDictEnabled(phoneticDictToggle.checked);
      }
    });
  }

  if (appContextToggle) {
    appContextToggle.addEventListener('change', () => {
      if (window.go?.main?.SettingsApp) {
        window.go.main.SettingsApp.SetAppContextEnabled(appContextToggle.checked);
      }
    });
  }

  if (livePreviewToggle) {
    livePreviewToggle.addEventListener('change', () => {
      if (window.go?.main?.SettingsApp) {
        window.go.main.SettingsApp.SetLivePreviewEnabled(livePreviewToggle.checked);
      }
    });
  }

  window.addEventListener('active-model-changed', updateSubsettingsVisibility);

  const setupChoiceListeners = (options, persist) => {
    options.forEach(option => {
      option.addEventListener('click', async () => {
        const previous = options.find(item => item.classList.contains('active'))?.dataset.value;
        setActiveOption(options, option.dataset.value);
        if (!window.go?.main?.SettingsApp) return;
        try {
          await persist(option.dataset.value);
        } catch (err) {
          setActiveOption(options, previous);
          console.error('Failed to update LLM refinement setting', err);
        }
      });
    });
  };

  setupChoiceListeners(modeOptions, val => window.go.main.SettingsApp.SetLLMRefinementMode(val));
  setupChoiceListeners(toneOptions, val => window.go.main.SettingsApp.SetLLMTone(val));

  // Context window slider (snaps to powers of 2: 2048, 4096, 8192, 16384, 32768)
  const CTX_STEPS = [2048, 4096, 8192, 16384, 32768];
  const CTX_LABELS = ['2K', '4K', '8K', '16K', '32K'];
  const ctxSlider = document.getElementById('llmContextSlider');
  const ctxLabel  = document.getElementById('llmContextLabel');

  function ctxSizeToIndex(size) {
    for (let i = 0; i < CTX_STEPS.length; i++) {
      if (size <= CTX_STEPS[i]) return i;
    }
    return CTX_STEPS.length - 1;
  }

  if (ctxSlider && ctxLabel) {
    const savedSize = cfg?.llm_context_size || 4096;
    const initIdx = ctxSizeToIndex(savedSize);
    ctxSlider.value = initIdx;
    ctxLabel.textContent = CTX_LABELS[initIdx];

    ctxSlider.addEventListener('input', () => {
      ctxLabel.textContent = CTX_LABELS[ctxSlider.value];
    });

    ctxSlider.addEventListener('change', async () => {
      const size = CTX_STEPS[ctxSlider.value];
      ctxLabel.textContent = CTX_LABELS[ctxSlider.value];
      if (window.go?.main?.SettingsApp) {
        try {
          await window.go.main.SettingsApp.SetLLMContextSize(size);
        } catch (err) {
          console.error('Failed to update LLM context size', err);
        }
      }
    });
  }
}

export async function setupProcessingEngine() {
  const buttons = Array.from(document.querySelectorAll('.engine-option'));
  const gpuContainer = document.getElementById('gpuSelectionItem');
  if (!buttons.length) return;

  const cfg = window.go?.main?.SettingsApp
    ? await window.go.main.SettingsApp.GetConfig()
    : null;

  let currentEngine = cfg?.processing_engine === 'vulkan' ? 'vulkan' : 'cpu';

  const render = () => {
    buttons.forEach((btn) => {
      const active = btn.dataset.engine === currentEngine;
      btn.classList.toggle('active', active);
      btn.setAttribute('aria-pressed', active ? 'true' : 'false');
    });
    if (gpuContainer) {
      gpuContainer.style.display = currentEngine === 'vulkan' ? 'flex' : 'none';
    }
  };

  render();

  buttons.forEach((btn) => {
    btn.addEventListener('click', async () => {
      const nextEngine = btn.dataset.engine === 'vulkan' ? 'vulkan' : 'cpu';
      if (nextEngine === currentEngine) return;
      currentEngine = nextEngine;
      render();
      if (window.go?.main?.SettingsApp) {
        await window.go.main.SettingsApp.SetProcessingEngine(currentEngine);
      }
    });
  });
}

export async function setupGPUSelector() {
  const container = document.getElementById('gpuSelectionItem');
  const dropdown = document.getElementById('gpuDropdown');
  const label = document.getElementById('gpuLabel');
  const menu = document.getElementById('gpuDropdownMenu');
  if (!container || !dropdown || !label || !menu) return;

  const cfg = window.go?.main?.SettingsApp
    ? await window.go.main.SettingsApp.GetConfig()
    : null;

  const selectedGpu = cfg?.selected_gpu || 'Default';
  label.textContent = selectedGpu;

  const trigger = dropdown.querySelector('.dropdown-trigger');
  trigger.onclick = (e) => {
    e.stopPropagation();
    dropdown.classList.toggle('open');
  };

  document.addEventListener('click', () => {
    dropdown.classList.remove('open');
  });

  if (window.go?.main?.SettingsApp) {
    const gpus = await window.go.main.SettingsApp.GetGPUDevices();
    menu.innerHTML = `<div class="dropdown-item ${selectedGpu === 'Default' ? 'active' : ''}" data-value="Default">Default</div>`;

    gpus.forEach((gpu) => {
      const active = gpu === selectedGpu;
      const item = document.createElement('div');
      item.className = `dropdown-item ${active ? 'active' : ''}`;
      item.dataset.value = gpu;
      item.textContent = gpu;
      menu.appendChild(item);
    });

    const items = menu.querySelectorAll('.dropdown-item');
    items.forEach((item) => {
      item.onclick = async (e) => {
        e.stopPropagation();
        const val = item.dataset.value;
        label.textContent = val;
        items.forEach(i => i.classList.toggle('active', i.dataset.value === val));
        dropdown.classList.remove('open');
        await window.go.main.SettingsApp.SetSelectedGPU(val);
      };
    });
  }
}

export async function setupKeybinds() {
  const btn = document.getElementById('remapBtn');
  const k1Label = document.getElementById('k1Label');
  const k2Label = document.getElementById('k2Label');
  const sideK1 = document.getElementById('sideK1');
  const sideK2 = document.getElementById('sideK2');
  if (!btn) return;

  let cfg = window.go?.main?.SettingsApp
    ? await window.go.main.SettingsApp.GetConfig()
    : null;

  const copilotToggle = document.getElementById('copilotKeyToggle');
  const isCopilot = cfg && cfg.keybind1_rawcode === 255;
  if (copilotToggle) {
    copilotToggle.checked = isCopilot;
  }

  const updateUIForCopilot = (active) => {
    const plusSpanEl = btn.querySelector('.kbd-plus');
    const sidePlusEl = sideK1 ? sideK1.nextSibling : null;
    
    if (active) {
      k1Label.textContent = "Copilot";
      k2Label.style.display = 'none';
      if (plusSpanEl) plusSpanEl.style.display = 'none';
      btn.style.opacity = '0.6';
      btn.style.pointerEvents = 'none';
      
      if (sideK1) {
        sideK1.textContent = "Copilot";
        if (sidePlusEl) sidePlusEl.style.display = 'none';
      }
      if (sideK2) {
        sideK2.style.display = 'none';
      }
    } else {
      k1Label.textContent = cfg ? cfg.keybind1_name : "Ctrl";
      k2Label.textContent = cfg ? cfg.keybind2_name : "Win";
      k2Label.style.display = 'inline-block';
      if (plusSpanEl) plusSpanEl.style.display = 'inline';
      btn.style.opacity = '1';
      btn.style.pointerEvents = 'auto';
      
      if (sideK1) {
        sideK1.textContent = k1Label.textContent;
        if (sidePlusEl) sidePlusEl.style.display = 'inline';
      }
      if (sideK2) {
        sideK2.textContent = k2Label.textContent;
        sideK2.style.display = 'inline-block';
      }
    }
  };

  updateUIForCopilot(isCopilot);

  if (copilotToggle) {
    copilotToggle.addEventListener('change', async () => {
      if (copilotToggle.checked) {
        updateUIForCopilot(true);
        if (window.go?.main?.SettingsApp) {
          await window.go.main.SettingsApp.SetKeybinds(255, "Copilot", 255, "Copilot");
        }
      } else {
        cfg = {
          keybind1_rawcode: 162,
          keybind1_name: "Ctrl",
          keybind2_rawcode: 91,
          keybind2_name: "Win"
        };
        updateUIForCopilot(false);
        if (window.go?.main?.SettingsApp) {
          await window.go.main.SettingsApp.SetKeybinds(162, "Ctrl", 91, "Win");
        }
      }
    });
  }

  let isRecording = false;
  let capturedKeys = [];

  function getRawCode(e) {
    if (e.keyCode === 17) return e.location === 2 ? 163 : 162; // Ctrl
    if (e.keyCode === 16) return e.location === 2 ? 161 : 160; // Shift
    if (e.keyCode === 18) return e.location === 2 ? 165 : 164; // Alt
    if (e.keyCode === 91) return 91; // LWin
    if (e.keyCode === 92) return 92; // RWin
    return e.keyCode;
  }

  function getFriendlyName(e) {
    let name = e.code.replace('Left', '').replace('Right', '').replace('Key', '').replace('Digit', '');
    if (name === 'Meta') return 'Win';
    if (name === 'Control') return 'Ctrl';
    return name || String.fromCharCode(e.keyCode);
  }

  const handleKeydown = async (e) => {
    e.preventDefault();
    e.stopPropagation();
    
    const raw = getRawCode(e);
    const name = getFriendlyName(e);

    // Prevent identical keys (must be a combination)
    if (capturedKeys.length === 1 && capturedKeys[0].raw === raw) return;

    capturedKeys.push({ raw, name });

    if (capturedKeys.length === 1) {
      k1Label.textContent = name;
      k2Label.textContent = "...";
    }

    if (capturedKeys.length === 2) {
      k2Label.textContent = name;
      if (sideK1) sideK1.textContent = capturedKeys[0].name;
      if (sideK2) sideK2.textContent = name;
      window.removeEventListener('keydown', handleKeydown, true);
      btn.classList.remove('recording');
      isRecording = false;

      // Save to backend
      if (window.go?.main?.SettingsApp) {
        await window.go.main.SettingsApp.SetKeybinds(
          capturedKeys[0].raw, capturedKeys[0].name,
          capturedKeys[1].raw, capturedKeys[1].name
        );
        cfg = await window.go.main.SettingsApp.GetConfig();
      }
      if (copilotToggle) {
        copilotToggle.checked = false;
      }
    }
  };

  btn.addEventListener('click', async () => {
    if (isRecording) return;
    isRecording = true;
    capturedKeys = [];
    if (window.go?.main?.SettingsApp) {
      await window.go.main.SettingsApp.SetKeybindCaptureActive(true);
    }
    btn.classList.add('recording');
    k1Label.textContent = "...";
    k2Label.textContent = "...";
    window.addEventListener('keydown', handleKeydown, true);
  });
}

export async function setupStartupSettings() {
  const startupToggle = document.getElementById('startupToggle');
  const minimizedToggle = document.getElementById('startMinimizedToggle');
  if (!startupToggle || !minimizedToggle) return;

  const cfg = window.go?.main?.SettingsApp
    ? await window.go.main.SettingsApp.GetConfig()
    : null;

  startupToggle.checked = cfg ? cfg.start_on_startup : false;
  minimizedToggle.checked = cfg ? cfg.start_minimized : false;

  startupToggle.addEventListener('change', async () => {
    const nextValue = startupToggle.checked;
    if (!window.go?.main?.SettingsApp) return;
    try {
      await window.go.main.SettingsApp.SetStartOnStartup(nextValue);
    } catch (err) {
      startupToggle.checked = !nextValue;
      console.error('Failed to update startup setting', err);
      showToast('Could not update the Windows startup setting.', 'error');
    }
  });

  minimizedToggle.addEventListener('change', async () => {
    const nextValue = minimizedToggle.checked;
    if (!window.go?.main?.SettingsApp) return;
    try {
      await window.go.main.SettingsApp.SetStartMinimized(nextValue);
    } catch (err) {
      minimizedToggle.checked = !nextValue;
      console.error('Failed to update start minimized setting', err);
      showToast('Could not update the start minimized setting.', 'error');
    }
  });
}

export async function setupStorageSettings() {
  const audioDropdown = document.getElementById('audioRetentionDropdown');
  const transDropdown = document.getElementById('transcriptionRetentionDropdown');
  const purgeBtn = document.getElementById('purgeNowBtn');
  if (!audioDropdown || !transDropdown || !purgeBtn) return;

  const audioTrigger = audioDropdown.querySelector('.dropdown-trigger');
  const audioLabel = document.getElementById('audioRetentionLabel');
  const audioItems = audioDropdown.querySelectorAll('.dropdown-item');

  const transTrigger = transDropdown.querySelector('.dropdown-trigger');
  const transLabel = document.getElementById('transcriptionRetentionLabel');
  const transItems = transDropdown.querySelectorAll('.dropdown-item');

  let currentAudioVal = 7;
  let currentTransVal = 30;

  const getLabelText = (val) => {
    val = parseInt(val, 10);
    if (val === -1 || val === 99999 || val <= 0) return 'Forever';
    return val === 1 ? '1 Day' : `${val} Days`;
  };

  const cfg = window.go?.main?.SettingsApp
    ? await window.go.main.SettingsApp.GetConfig()
    : null;

  if (cfg) {
    currentAudioVal = cfg.audio_retention_days;
    currentTransVal = cfg.transcription_retention_days;
    
    audioLabel.textContent = getLabelText(currentAudioVal);
    audioItems.forEach(item => {
      const active = parseInt(item.getAttribute('data-value'), 10) === currentAudioVal;
      item.classList.toggle('active', active);
    });

    transLabel.textContent = getLabelText(currentTransVal);
    transItems.forEach(item => {
      const active = parseInt(item.getAttribute('data-value'), 10) === currentTransVal;
      item.classList.toggle('active', active);
    });
  }

  const persist = () => {
    if (window.go?.main?.SettingsApp) {
      window.go.main.SettingsApp.SetRetention(
        currentAudioVal,
        currentTransVal
      );
    }
  };

  // Audio dropdown trigger
  audioTrigger.addEventListener('click', (e) => {
    e.stopPropagation();
    audioDropdown.classList.toggle('open');
    transDropdown.classList.remove('open');
  });

  audioItems.forEach(item => {
    item.addEventListener('click', (e) => {
      e.stopPropagation();
      currentAudioVal = parseInt(item.getAttribute('data-value'), 10);
      audioLabel.textContent = getLabelText(currentAudioVal);
      audioItems.forEach(i => i.classList.toggle('active', i === item));
      audioDropdown.classList.remove('open');
      persist();
    });
  });

  // Transcription dropdown trigger
  transTrigger.addEventListener('click', (e) => {
    e.stopPropagation();
    transDropdown.classList.toggle('open');
    audioDropdown.classList.remove('open');
  });

  transItems.forEach(item => {
    item.addEventListener('click', (e) => {
      e.stopPropagation();
      currentTransVal = parseInt(item.getAttribute('data-value'), 10);
      transLabel.textContent = getLabelText(currentTransVal);
      transItems.forEach(i => i.classList.toggle('active', i === item));
      transDropdown.classList.remove('open');
      persist();
    });
  });

  // Close dropdowns on click outside
  document.addEventListener('click', () => {
    audioDropdown.classList.remove('open');
    transDropdown.classList.remove('open');
  });

  purgeBtn.addEventListener('click', (e) => {
    e.stopPropagation();
    showCustomConfirm({
      title: 'Clear All Cache?',
      message: 'This will permanently delete all raw audio files and transcription texts. Your historical stats will be preserved.',
      confirmText: 'Clear Everything',
      onConfirm: async () => {
        if (window.go?.main?.SettingsApp) {
          purgeBtn.disabled = true;
          purgeBtn.textContent = 'Cleaning...';
          try {
            await window.go.main.SettingsApp.PurgeNow();
            await loadDashboard();
            purgeBtn.textContent = 'Done!';
            setTimeout(() => {
              purgeBtn.textContent = 'Clean Cache Now';
              purgeBtn.disabled = false;
            }, 1500);
          } catch (err) {
            console.error(err);
            purgeBtn.textContent = 'Error';
            setTimeout(() => {
              purgeBtn.textContent = 'Clean Cache Now';
              purgeBtn.disabled = false;
            }, 1500);
          }
        }
      }
    });
  });
}

export async function setupDataFolderSettings() {
  const selectBtn = document.getElementById('selectFolderBtn');
  const folderDesc = document.getElementById('dataFolderDesc');
  if (!selectBtn || !folderDesc) return;

  const updatePathDisplay = async () => {
    const cfg = window.go?.main?.SettingsApp
      ? await window.go.main.SettingsApp.GetConfig()
      : null;
    if (cfg && cfg.data_folder) {
      folderDesc.textContent = cfg.data_folder;
    } else {
      folderDesc.textContent = 'Default';
    }
  };

  // Initial load
  await updatePathDisplay();

  selectBtn.addEventListener('click', async (e) => {
    e.stopPropagation();
    if (!window.go?.main?.SettingsApp) return;

    try {
      const selectedPath = await window.go.main.SettingsApp.SelectDataFolder();
      if (!selectedPath) {
        // User cancelled dialog
        return;
      }

      // Show migrating loader state
      selectBtn.disabled = true;
      selectBtn.textContent = 'Migrating...';
      folderDesc.textContent = `Migrating files to: ${selectedPath}...`;

      await window.go.main.SettingsApp.SetDataFolder(selectedPath);

      selectBtn.textContent = 'Done!';
      await updatePathDisplay();
      
      // Reload dashboard stats and history from the new database path
      await loadDashboard();

      setTimeout(() => {
        selectBtn.textContent = 'Change Folder';
        selectBtn.disabled = false;
      }, 1500);
    } catch (err) {
      console.error('Migration failed:', err);
      selectBtn.textContent = 'Error';
      await updatePathDisplay();
      setTimeout(() => {
        selectBtn.textContent = 'Change Folder';
        selectBtn.disabled = false;
      }, 1500);
    }
  });
}

// Authentic Brand Logos and Icons for Model Families
const MODEL_FAMILY_ICONS = {
  openai: `<img src="${openaiLogo}" alt="OpenAI" class="brand-logo-img" />`,
  indic: `<img src="${ai4bharatLogo}" alt="AI4Bharat" class="brand-logo-img" style="object-fit: contain; padding: 2px;" />`,
  cactus: `<img src="${cactusLogo}" alt="Cactus Compute" class="brand-logo-img" style="object-fit: contain; padding: 2px;" />`,
  google: `<svg viewBox="0 0 24 24" width="20" height="20"><path fill="#4285F4" d="M23.745 12.27c0-.7-.06-1.4-.19-2.07H12v4.51h6.6c-.29 1.52-1.14 2.82-2.4 3.68v3.05h3.88c2.27-2.09 3.66-5.17 3.66-9.17z"/><path fill="#34A853" d="M12 24c3.24 0 5.95-1.08 7.93-2.91l-3.88-3.05c-1.08.72-2.45 1.16-4.05 1.16-3.12 0-5.77-2.1-6.72-4.93H1.25v3.15C3.26 21.36 7.33 24 12 24z"/><path fill="#FBBC05" d="M5.28 14.27c-.25-.72-.38-1.49-.38-2.27s.13-1.55.38-2.27V6.58H1.25C.45 8.18 0 9.99 0 12s.45 3.82 1.25 5.42l4.03-3.15z"/><path fill="#EA4335" d="M12 4.75c1.77 0 3.35.61 4.6 1.8l3.42-3.42C17.95 1.19 15.24 0 12 0 7.33 0 3.26 2.64 1.25 6.58l4.03 3.15c.95-2.83 3.6-4.98 6.72-4.98z"/></svg>`,
  superwhisper: `<img src="${superwhisperLogo}" alt="Superwhisper" class="brand-logo-img" />`,
  qwen: `<img src="${qwenLogo}" alt="Qwen" class="brand-logo-img" style="object-fit: contain; padding: 2px;" />`,
  hf: `<img src="${hfLogo}" alt="Hugging Face" class="brand-logo-img" style="object-fit: contain; padding: 1px;" />`,
  sarvam: `<img src="${sarvamLogo}" alt="Sarvam AI" class="brand-logo-img" style="object-fit: cover; border-radius: 6px;" />`,
  nvidia: `<img src="${nvidiaLogo}" alt="NVIDIA" class="brand-logo-img" style="object-fit: cover;" />`,
  moondream: `<img src="${moondreamLogo}" alt="Moondream" class="brand-logo-img" style="object-fit: contain;" />`,
  bodhan: `<img src="${bodhanLogo}" alt="Bodhan AI" class="brand-logo-img" style="object-fit: contain; padding: 1px;" />`,
  telegram: `<svg viewBox="0 0 24 24" width="22" height="22" aria-label="Telegram"><circle cx="12" cy="12" r="12" fill="#2AABEE"/><path fill="#ffffff" d="M5.491 11.74l11.57-4.461c.537-.194 1.006.131.832.943l.001-.001-1.97 9.281c-.146.658-.537.818-1.084.508l-3-2.211-1.447 1.394c-.16.16-.295.295-.605.295l.213-3.053 5.56-5.023c.242-.213-.054-.333-.373-.121l-6.871 4.326-2.962-.924c-.643-.204-.657-.643.136-.953z"/></svg>`
};

const TINYASR_LANGUAGES = [
  { value: 'auto', label: 'Auto-Detect (75 languages)' },
  { value: 'en', label: 'English' },
  { value: 'af', label: 'Afrikaans' },
  { value: 'sq', label: 'Albanian' },
  { value: 'am', label: 'Amharic' },
  { value: 'ar', label: 'Arabic' },
  { value: 'hy', label: 'Armenian' },
  { value: 'as', label: 'Assamese' },
  { value: 'az', label: 'Azerbaijani' },
  { value: 'ba', label: 'Bashkir' },
  { value: 'be', label: 'Belarusian' },
  { value: 'bn', label: 'Bengali' },
  { value: 'bs', label: 'Bosnian' },
  { value: 'bg', label: 'Bulgarian' },
  { value: 'my', label: 'Burmese' },
  { value: 'yue', label: 'Cantonese' },
  { value: 'zh-Hans', label: 'Chinese (Simplified)' },
  { value: 'zh-Hant', label: 'Chinese (Traditional)' },
  { value: 'hr', label: 'Croatian' },
  { value: 'cs', label: 'Czech' },
  { value: 'da', label: 'Danish' },
  { value: 'nl', label: 'Dutch' },
  { value: 'et', label: 'Estonian' },
  { value: 'fi', label: 'Finnish' },
  { value: 'fr', label: 'French' },
  { value: 'ka', label: 'Georgian' },
  { value: 'de', label: 'German' },
  { value: 'el', label: 'Greek' },
  { value: 'gu', label: 'Gujarati' },
  { value: 'he', label: 'Hebrew' },
  { value: 'hi', label: 'Hindi' },
  { value: 'hu', label: 'Hungarian' },
  { value: 'is', label: 'Icelandic' },
  { value: 'id', label: 'Indonesian' },
  { value: 'it', label: 'Italian' },
  { value: 'ja', label: 'Japanese (Kanji + Kana)' },
  { value: 'ja-Hira', label: 'Japanese (Hiragana)' },
  { value: 'ja-Kana', label: 'Japanese (Katakana)' },
  { value: 'kn', label: 'Kannada' },
  { value: 'kk', label: 'Kazakh' },
  { value: 'km', label: 'Khmer' },
  { value: 'ko', label: 'Korean' },
  { value: 'ku-Kurmanji', label: 'Kurdish (Kurmanji)' },
  { value: 'ku-Sorani', label: 'Kurdish (Sorani)' },
  { value: 'ky', label: 'Kyrgyz' },
  { value: 'lo', label: 'Lao' },
  { value: 'lv', label: 'Latvian' },
  { value: 'lt', label: 'Lithuanian' },
  { value: 'mk', label: 'Macedonian' },
  { value: 'ms', label: 'Malay' },
  { value: 'ml', label: 'Malayalam' },
  { value: 'mr', label: 'Marathi' },
  { value: 'mn', label: 'Mongolian' },
  { value: 'no-Bokmål', label: 'Norwegian (Bokmål)' },
  { value: 'no-Nynorsk', label: 'Norwegian (Nynorsk)' },
  { value: 'or', label: 'Odia' },
  { value: 'fa', label: 'Persian' },
  { value: 'pl', label: 'Polish' },
  { value: 'pt', label: 'Portuguese' },
  { value: 'pa', label: 'Punjabi' },
  { value: 'ro', label: 'Romanian' },
  { value: 'ru', label: 'Russian' },
  { value: 'sr', label: 'Serbian (Cyrillic)' },
  { value: 'sr_latn', label: 'Serbian (Latin)' },
  { value: 'si', label: 'Sinhala' },
  { value: 'sk', label: 'Slovak' },
  { value: 'sl', label: 'Slovenian' },
  { value: 'es', label: 'Spanish' },
  { value: 'sv', label: 'Swedish' },
  { value: 'tg', label: 'Tajik' },
  { value: 'ta', label: 'Tamil' },
  { value: 'tt', label: 'Tatar' },
  { value: 'te', label: 'Telugu' },
  { value: 'th', label: 'Thai' },
  { value: 'tr', label: 'Turkish' },
  { value: 'tk', label: 'Turkmen' },
  { value: 'uk', label: 'Ukrainian' },
  { value: 'ur', label: 'Urdu' },
  { value: 'uz-Latn', label: 'Uzbek (Latin)' },
  { value: 'uz-Latin-Russian', label: 'Uzbek (Mixed)' },
  { value: 'uz-Cyrl', label: 'Uzbek (Cyrillic)' },
  { value: 'vi', label: 'Vietnamese' }
];

const INDIC_TRANSCRIBE_LANGUAGES = [
  { value: 'hi', label: 'Hindi (hi)' },
  { value: 'ml', label: 'Malayalam (ml)' },
  { value: 'ta', label: 'Tamil (ta)' },
  { value: 'te', label: 'Telugu (te)' },
  { value: 'kn', label: 'Kannada (kn)' },
  { value: 'bn', label: 'Bengali (bn)' },
  { value: 'mr', label: 'Marathi (mr)' },
  { value: 'gu', label: 'Gujarati (gu)' },
  { value: 'pa', label: 'Punjabi (pa)' },
  { value: 'or', label: 'Odia (or)' },
  { value: 'as', label: 'Assamese (as)' },
  { value: 'ur', label: 'Urdu (ur)' },
  { value: 'en', label: 'English (en)' },
  { value: 'ne', label: 'Nepali (ne)' },
  { value: 'sa', label: 'Sanskrit (sa)' },
  { value: 'sd', label: 'Sindhi (sd)' },
  { value: 'ks', label: 'Kashmiri (ks)' },
  { value: 'gom', label: 'Konkani (gom)' },
  { value: 'mai', label: 'Maithili (mai)' },
  { value: 'mni', label: 'Manipuri (mni)' },
  { value: 'brx', label: 'Bodo (brx)' },
  { value: 'doi', label: 'Dogri (doi)' },
  { value: 'sat', label: 'Santali (sat)' },
  { value: 'bho', label: 'Bhojpuri (bho)' },
  { value: 'bhb', label: 'Bhili (bhb)' },
  { value: 'bgc', label: 'Haryanvi (bgc)' },
  { value: 'hne', label: 'Chhattisgarhi (hne)' }
];

// Family Definitions that group models together
const MODEL_FAMILIES_DEF = [
  {
    familyId: 'whisper',
    type: 'whisper',
    name: 'OpenAI Whisper',
    provider: 'OpenAI',
    iconKey: 'openai',
    iconClass: 'provider-openai',
    description: 'Reliable speech-to-text for English, Malayalam, and 99+ languages.',
    variantMatcher: (m) => m.model_type === 'whisper' && (m.id.startsWith('tiny') || m.id.startsWith('base') || m.id.startsWith('small') || m.id.startsWith('medium') || m.id.startsWith('large') || m.id.startsWith('adalat-')),
    variants: [
      { label: 'Fastest (EN)', id: 'tiny' },
      { label: 'Light (EN)', id: 'base' },
      { label: 'Balanced (EN)', id: 'small' },
      { label: 'Accurate (EN)', id: 'medium' },
      { label: 'Best Quality (EN)', id: 'large-turbo' },
      { label: 'Fastest (Multi)', id: 'tiny-multilingual' },
      { label: 'Light (Multi)', id: 'base-multilingual' },
      { label: 'Balanced (Multi)', id: 'small-multilingual' },
      { label: 'Malayalam Pro', id: 'adalat-medium-ml-rmft' },
      { label: 'Malayalam Plus', id: 'adalat-medium-ml-high-lr' },
      { label: 'Malayalam Light', id: 'adalat-small-ml-high-lr' },
      { label: 'Malayalam Balanced', id: 'adalat-small-ml-rmft' },
    ]
  },
  {
    familyId: 'telegram-tinyasr',
    type: 'whisper',
    name: 'Telegram TinyASR',
    provider: 'Telegram',
    iconKey: 'telegram',
    iconClass: 'provider-telegram',
    description: 'Ultra-fast INT4 ASR (~76 MB core with English & Malayalam). Other languages auto-download on demand when detected.',
    variantMatcher: (m) => m.id === 'telegram-tinyasr',
    variants: [
      { label: 'INT4 (75 Languages)', id: 'telegram-tinyasr' }
    ]
  },
  {
    familyId: 'cactus-whistle',
    type: 'whisper',
    name: 'Cactus Whistle',
    provider: 'Cactus Compute',
    iconKey: 'cactus',
    iconClass: 'provider-cactus',
    description: 'Ultra-lightweight speech recognition that runs fast on any computer.',
    variantMatcher: (m) => m.id === 'cactus-whistle',
    variants: [
      { label: 'Standard', id: 'cactus-whistle' }
    ]
  },
  {
    familyId: 'parakeet-tdt',
    type: 'whisper',
    name: 'NVIDIA Parakeet TDT v3',
    provider: 'NVIDIA',
    iconKey: 'nvidia',
    iconClass: 'provider-nvidia',
    description: 'Fast, high-accuracy multilingual speech recognition with built-in punctuation.',
    variantMatcher: (m) => m.id === 'parakeet-tdt-v3',
    variants: [
      { label: 'Standard', id: 'parakeet-tdt-v3' }
    ]
  },
  {
    familyId: 'parakeet-redux',
    type: 'whisper',
    name: 'Parakeet Redux',
    provider: 'Moondream',
    iconKey: 'moondream',
    iconClass: 'provider-moondream',
    description: 'Ultra-compressed 1.58-bit Parakeet TDT for faster CPU dictation with low memory.',
    variantMatcher: (m) => m.id === 'parakeet-redux',
    variants: [
      { label: 'Standard', id: 'parakeet-redux' }
    ]
  },
  {
    familyId: 'indic-conformer',
    type: 'whisper',
    name: 'Indic Conformer',
    provider: 'AI4Bharat',
    iconKey: 'indic',
    iconClass: 'provider-indic',
    description: 'Dedicated Malayalam speech-to-text model.',
    variantMatcher: (m) => m.id.startsWith('indic-conformer'),
    variants: [
      { label: 'Fast', id: 'indic-conformer-120m-int8' },
      { label: 'High Accuracy', id: 'indic-conformer-120m-fp32' }
    ]
  },
  {
    familyId: 'indic-transcribe-core',
    type: 'whisper',
    name: 'Indic-Transcribe Core',
    provider: 'Bodhan AI',
    iconKey: 'bodhan',
    iconClass: 'provider-bodhan',
    description: '1.2B multilingual ASR for 25 Indian languages + English in native script.',
    variantMatcher: (m) => m.id.startsWith('indic-transcribe-core-'),
    variants: [
      { label: 'Fast (INT4)', id: 'indic-transcribe-core-q4' },
      { label: 'High Accuracy (INT8)', id: 'indic-transcribe-core-int8' }
    ]
  },
  {
    familyId: 'indic-transcribe-flex',
    type: 'whisper',
    name: 'Indic-Transcribe Flex',
    provider: 'Bodhan AI',
    iconKey: 'bodhan',
    iconClass: 'provider-bodhan',
    description: '1.2B flexible ASR for 27 Indian languages with native, code-mixed, and Romanized modes.',
    variantMatcher: (m) => m.id.startsWith('indic-transcribe-flex-'),
    variants: [
      { label: 'Balanced (INT8)', id: 'indic-transcribe-flex-int8' },
      { label: 'High Accuracy (FP32)', id: 'indic-transcribe-flex-fp32' }
    ]
  },
  {
    familyId: 'gemma4-audio',
    type: 'whisper',
    name: 'Gemma 4 E2B (Direct Audio)',
    provider: 'Google',
    iconKey: 'google',
    iconClass: 'provider-google',
    description: 'Listens directly to your voice for high-accuracy English and Malayalam transcription.',
    variantMatcher: (m) => m.id === 'gemma4-e2b-audio',
    variants: [
      { label: 'Standard', id: 'gemma4-e2b-audio' }
    ]
  },
  {
    familyId: 'horizon-punct',
    type: 'llm',
    name: 'Horizon Punctuation & Case',
    provider: 'Horizon Labs',
    iconKey: 'hf',
    iconClass: 'provider-hf',
    description: 'Ultra-fast (~25 ms) INT8 ONNX punctuation & truecasing for 88 languages including Malayalam & English. Runs with zero LLM hallucination.',
    variantMatcher: (m) => m.id === 'horizon-punct-small',
    variants: [
      { label: 'INT8 ONNX (88 Languages)', id: 'horizon-punct-small' }
    ]
  },
  {
    familyId: 's1-mini',
    type: 'llm',
    name: 'S1-mini Normalizer',
    provider: 'Superwhisper',
    iconKey: 'superwhisper',
    iconClass: 'provider-super',
    description: 'Removes filler words, stutters, and formats numbers cleanly.',
    variantMatcher: (m) => m.id === 's1-mini',
    variants: [
      { label: 'Standard', id: 's1-mini' }
    ]
  },
  {
    familyId: 'gemma4',
    type: 'llm',
    name: 'Gemma 4 E2B',
    provider: 'Google',
    iconKey: 'google',
    iconClass: 'provider-google',
    description: 'Polishes grammar, punctuation, and tone with strong reasoning.',
    variantMatcher: (m) => m.id === 'gemma4-e2b',
    variants: [
      { label: 'Standard', id: 'gemma4-e2b' }
    ]
  },
  {
    familyId: 'qwen3',
    type: 'llm',
    name: 'Qwen 3 0.6B',
    provider: 'Alibaba',
    iconKey: 'qwen',
    iconClass: 'provider-qwen',
    description: 'Quickly formats and cleans up your text in real time.',
    variantMatcher: (m) => m.id === 'qwen3-0.6b',
    variants: [
      { label: 'Standard', id: 'qwen3-0.6b' }
    ]
  },
  {
    familyId: 'smollm2',
    type: 'llm',
    name: 'SmolLM2 135M',
    provider: 'HuggingFace',
    iconKey: 'hf',
    iconClass: 'provider-hf',
    description: 'Tiny text cleaner that uses very little memory.',
    variantMatcher: (m) => m.id === 'smollm2-135m',
    variants: [
      { label: 'Standard', id: 'smollm2-135m' }
    ]
  },
  {
    familyId: 'sarvam',
    type: 'llm',
    name: 'Sarvam 1 3B',
    provider: 'Sarvam AI',
    iconKey: 'sarvam',
    iconClass: 'provider-sarvam',
    description: 'Polishes English and Malayalam text together.',
    variantMatcher: (m) => m.id === 'sarvam-1-3b',
    variants: [
      { label: 'Standard', id: 'sarvam-1-3b' }
    ]
  }
];

// Track selected variant ID per family card in UI
const selectedVariantPerFamily = {};

// Selected sub-category (e.g. 'en' vs 'multi') per family
const selectedSubCategoryPerFamily = {};

function whisperVariantCategory(variant, model) {
  if (model?.language === 'malayalam' || variant.id.startsWith('adalat-')) return 'malayalam';
  if (model?.language === 'english' || variant.id.endsWith('.en') || variant.label.includes('(EN)')) return 'en';
  return 'multi';
}

const ICON_BOLT = `<svg class="model-meta-icon" viewBox="0 0 24 24" width="12" height="12" fill="currentColor"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/></svg>`;
const ICON_ACCURACY = `<svg class="model-meta-icon" viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="4"/></svg>`;
const ICON_DISK = `<svg class="model-meta-icon" viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><ellipse cx="12" cy="5" rx="9" ry="3"/><path d="M3 5v14c0 1.66 4 3 9 3s9-1.34 9-3V5"/><path d="M3 12c0 1.66 4 3 9 3s9-1.34 9-3"/></svg>`;
const ICON_CHECK = `<svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2.8" stroke-linecap="round" stroke-linejoin="round"><polyline points="20 6 9 17 4 12"/></svg>`;
const ICON_TRASH = `<svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="3 6 5 6 21 6"/><path d="M19 6l-1 14H6L5 6"/><path d="M10 11v6M14 11v6"/><path d="M9 6V4h6v2"/></svg>`;

function formatModelSize(model) {
  const mb = Number(model?.size_mb || 0);
  if (mb >= 1000) return `${(mb / 1024).toFixed(1)} GB`;
  if (mb > 0) return `${Math.round(mb)} MB`;
  return model?.parameters || '';
}

function getSpeedBadgeHtml(model) {
  const raw = `${model?.speed_label || ''} ${model?.speed_description || ''}`.toLowerCase();
  let bolts = 1;
  let label = 'Slower';
  if (/ultra|instant|0\.08|compact|lightweight/.test(raw)) {
    bolts = 3;
    label = 'Very Fast';
  } else if (/fast|2-4x|4x|real-?time|balanced|medium/.test(raw)) {
    bolts = 2;
    label = 'Fast';
  }
  const icons = `<span class="bolt-group">${ICON_BOLT.repeat(bolts)}</span>`;
  return `<span class="model-meta-item" title="Speed: ${label}"><span>Speed</span>${icons}</span>`;
}

function getAccuracyBadgeHtml(model) {
  const id = (model?.id || '').toLowerCase();
  const raw = `${model?.speed_label || ''} ${model?.speed_description || ''}`.toLowerCase();
  let level = 2;
  let label = 'Good';
  if (/gemma|large|medium|fp32|sarvam|adalat-medium/.test(id) || /accurate|high|best|reasoning|bilingual/.test(raw)) {
    level = 3;
    label = 'High';
  } else if (/tiny|135m|whistle/.test(id)) {
    level = 1;
    label = 'Basic';
  }
  const icons = `<span class="bolt-group">${ICON_ACCURACY.repeat(level)}</span>`;
  return `<span class="model-meta-item" title="Accuracy: ${label}"><span>Accuracy</span>${icons}</span>`;
}

function getLanguageLabel(model) {
  if (!model) return '';
  if (model.language === 'english' || model.id?.endsWith('.en')) return 'English';
  if (model.language === 'malayalam' || model.id?.startsWith('adalat-') || model.id?.startsWith('indic-conformer')) return 'Malayalam';
  if (model.id === 'sarvam-1-3b' || model.id === 'gemma4-e2b-audio') return 'English & Malayalam';
  if (model.model_type === 'llm') return 'Text Refinement';
  return 'Multilingual';
}

function renderModelMetaHtml(model) {
  const sizeStr = formatModelSize(model);
  const langLabel = getLanguageLabel(model);
  return `
    ${sizeStr ? `<span class="model-meta-item" title="${escapeHtml(model.filename || '')}">${ICON_DISK}<span>${sizeStr}</span></span>` : ''}
    ${getSpeedBadgeHtml(model)}
    ${getAccuracyBadgeHtml(model)}
    ${langLabel ? `<span class="model-meta-item model-lang-text">${langLabel}</span>` : ''}
    ${model.disabled_reason ? `<span class="model-meta-item model-unavailable-pill" title="${escapeHtml(model.disabled_reason)}">Unavailable</span>` : ''}
  `;
}

function renderModelActionsHtml(model) {
  if (model.is_downloading) {
    return `
      <div class="model-progress-container" style="min-width: 140px;">
        <div class="model-progress-bar-bg">
          <div class="model-progress-bar-fill" id="bar-${model.id}" style="width: ${model.download_progress}%"></div>
        </div>
        <div class="model-progress-text" id="text-${model.id}">Downloading... ${model.download_progress}%</div>
      </div>
    `;
  }
  if (model.is_disabled) {
    return `<button class="kbd-btn model-action-btn" disabled title="${escapeHtml(model.disabled_reason || 'This model is unavailable.')}">Unavailable</button>`;
  }
  if (model.is_downloaded) {
    return `
      ${model.is_active
        ? `<span class="badge model-active-badge">${ICON_CHECK}<span>Active</span></span>`
        : `<button class="kbd-btn activate-btn model-action-btn" data-id="${model.id}">Use This</button>`}
      ${!model.is_active
        ? `<button class="kbd-btn delete-btn model-action-btn danger icon-only" data-filename="${model.filename}" title="Delete model" aria-label="Delete model">${ICON_TRASH}</button>`
        : ''}
    `;
  }
  return `<button class="kbd-btn download-btn model-action-btn" data-id="${model.id}">Download</button>`;
}

const GEMMA_AUDIO_LANGUAGES = [
  { value: 'auto', label: 'Auto-Detect (Recommended)' },
  { value: 'English', label: 'English' },
  { value: 'Malayalam', label: 'Malayalam' },
  { value: 'Assamese', label: 'Assamese' },
  { value: 'Bengali', label: 'Bengali' },
  { value: 'Bodo', label: 'Bodo' },
  { value: 'Dogri', label: 'Dogri' },
  { value: 'Gujarati', label: 'Gujarati' },
  { value: 'Hindi', label: 'Hindi' },
  { value: 'Kannada', label: 'Kannada' },
  { value: 'Kashmiri', label: 'Kashmiri' },
  { value: 'Konkani', label: 'Konkani' },
  { value: 'Maithili', label: 'Maithili' },
  { value: 'Manipuri (Meitei)', label: 'Manipuri (Meitei)' },
  { value: 'Marathi', label: 'Marathi' },
  { value: 'Nepali', label: 'Nepali' },
  { value: 'Odia', label: 'Odia' },
  { value: 'Punjabi', label: 'Punjabi' },
  { value: 'Sanskrit', label: 'Sanskrit' },
  { value: 'Santali', label: 'Santali' },
  { value: 'Sindhi', label: 'Sindhi' },
  { value: 'Tamil', label: 'Tamil' },
  { value: 'Telugu', label: 'Telugu' },
  { value: 'Urdu', label: 'Urdu' },
];

let modelsEventsRegistered = false;
let latestRenderModels = null;

export async function setupModelsSettings() {
  const modelsDownloadedSTT = document.getElementById('modelsDownloadedSTT');
  const modelsDownloadedLLM = document.getElementById('modelsDownloadedLLM');
  const modelsAvailableSTT = document.getElementById('modelsAvailableSTT');
  const modelsAvailableLLM = document.getElementById('modelsAvailableLLM');

  if (!modelsDownloadedSTT && !document.getElementById('modelsDownloadedEnglish')) return;

  const renderModels = async () => {
    if (!window.go?.main?.SettingsApp) return;
    try {
      const [allModels, cfg] = await Promise.all([
        window.go.main.SettingsApp.GetModelsList().then(res => res || []),
        window.go.main.SettingsApp.GetConfig().catch(() => null),
      ]);
      const modelMap = {};
      allModels.forEach(m => { modelMap[m.id] = m; });

      const spokenLangs = (Array.isArray(cfg?.tinyasr_spoken_languages) && cfg.tinyasr_spoken_languages.length > 0)
        ? cfg.tinyasr_spoken_languages
        : ['en', 'ml'];
      const tinyLangLabelByCode = Object.fromEntries(TINYASR_LANGUAGES.map(l => [l.value, l.label]));
      const indicLangSet = new Set(INDIC_TRANSCRIBE_LANGUAGES.map(l => l.value));
      const tinyLangSet = new Set(TINYASR_LANGUAGES.filter(l => l.value !== 'auto').map(l => l.value));
      const parakeetLangSet = new Set(['en', 'bg', 'hr', 'cs', 'da', 'nl', 'et', 'fi', 'fr', 'de', 'el', 'hu', 'it', 'lv', 'lt', 'mt', 'pl', 'pt', 'ro', 'ru', 'sk', 'sl', 'es', 'sv', 'uk']);
      const whistleLangSet = new Set(['en', 'de', 'fr', 'es', 'it', 'nl', 'pl']);

      const getFamilySupportedSpoken = (fam) => {
        if (fam.type !== 'whisper') return { supported: spokenLangs, all: true, badge: '' };
        let supported = [];
        switch (fam.familyId) {
          case 'telegram-tinyasr':
            supported = spokenLangs.filter(c => tinyLangSet.has(c));
            break;
          case 'indic-transcribe-core':
          case 'indic-transcribe-flex':
            supported = spokenLangs.filter(c => indicLangSet.has(c));
            break;
          case 'parakeet-tdt':
          case 'parakeet-redux':
            supported = spokenLangs.filter(c => parakeetLangSet.has(c));
            break;
          case 'cactus-whistle':
            supported = spokenLangs.filter(c => whistleLangSet.has(c));
            break;
          case 'indic-conformer':
            supported = spokenLangs.filter(c => c === 'ml');
            break;
          default:
            // Whisper multilingual & Gemma Audio support all spoken languages
            supported = [...spokenLangs];
            break;
        }
        const names = supported.map(c => tinyLangLabelByCode[c] || c);
        let badge = '';
        if (supported.length === 0) {
          badge = 'Incompatible language';
        } else if (supported.length === spokenLangs.length) {
          badge = spokenLangs.length >= 2 ? 'All your languages' : names[0];
        } else {
          badge = `${names.join(', ')} only`;
        }
        return { supported, all: supported.length === spokenLangs.length, badge };
      };

      // Clear containers
      if (modelsDownloadedSTT) modelsDownloadedSTT.innerHTML = '';
      if (modelsDownloadedLLM) modelsDownloadedLLM.innerHTML = '';
      if (modelsAvailableSTT) modelsAvailableSTT.innerHTML = '';
      if (modelsAvailableLLM) modelsAvailableLLM.innerHTML = '';

      // Unified "Languages You Speak" bar at top of Speech-to-Text models
      if (modelsDownloadedSTT) {
        const bar = document.createElement('div');
        bar.style.cssText = 'display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:10px;padding:10px 14px;margin-bottom:12px;border-radius:12px;background:var(--bg-elevated);border:1px solid var(--border);';
        const langChips = spokenLangs.map(c => `<span style="display:inline-flex;align-items:center;padding:2px 9px;border-radius:999px;background:var(--accent-soft);color:var(--text-primary);font-size:12px;font-weight:600;">${escapeHtml(tinyLangLabelByCode[c] || c)}</span>`).join('');
        bar.innerHTML = `
          <div style="display:flex;flex-wrap:wrap;align-items:center;gap:8px;">
            <span style="font-size:12px;font-weight:600;color:var(--text-secondary);">Languages you speak</span>
            <div style="display:flex;flex-wrap:wrap;gap:5px;">${langChips}</div>
          </div>
          <button type="button" class="unifiedSpokenLangBtn" style="background:var(--text-primary);color:var(--bg-app);border:none;border-radius:999px;padding:5px 12px;font-size:12px;font-weight:600;cursor:pointer;">Change…</button>
        `;
        bar.querySelector('.unifiedSpokenLangBtn')?.addEventListener('click', () => {
          openSpokenLanguagesModal({
            initialSelected: spokenLangs,
            allowCancel: true,
            onSaved: () => renderModels()
          });
        });
        modelsDownloadedSTT.appendChild(bar);
      }

      // Helper to render family card
      // mode: 'downloaded' | 'available'
      const renderFamilyCard = (fam, mode) => {
        const langSupport = getFamilySupportedSpoken(fam);
        // Automatically hide models in Available list that don't support ANY of the user's spoken languages
        if (fam.type === 'whisper' && mode === 'available' && langSupport.supported.length === 0) {
          return null;
        }
        // Filter variants based on mode
        const relevantVariants = fam.variants.filter(v => {
          const m = modelMap[v.id];
          if (!m) return false;
          if (mode === 'downloaded') {
            return m.is_downloaded || m.is_downloading;
          } else {
            return !m.is_downloaded && !m.is_downloading;
          }
        });

        if (relevantVariants.length === 0) return null;

        const categories = new Set(relevantVariants.map(v => whisperVariantCategory(v, modelMap[v.id])));
        const hasEn = categories.has('en');
        const hasMulti = categories.has('multi');
        const hasMalayalam = categories.has('malayalam');
        const isMultiLayer = categories.size > 1;
        const filterByCategory = (category) => relevantVariants.filter(v => whisperVariantCategory(v, modelMap[v.id]) === category);

        // Determine active language category if this family has multiple languages.
        let currentSubCat = selectedSubCategoryPerFamily[fam.familyId + '_' + mode];
        if (!currentSubCat || !categories.has(currentSubCat)) {
          // Default to active model's category, or first available
          const activeV = relevantVariants.find(v => modelMap[v.id]?.is_active);
          if (activeV) {
            currentSubCat = whisperVariantCategory(activeV, modelMap[activeV.id]);
          } else if (hasEn) {
            currentSubCat = 'en';
          } else if (hasMalayalam) {
            currentSubCat = 'malayalam';
          } else {
            currentSubCat = 'multi';
          }
          selectedSubCategoryPerFamily[fam.familyId + '_' + mode] = currentSubCat;
        }

        // Visible variants for current sub-category
        let visibleVariants = relevantVariants;
        if (isMultiLayer) {
          visibleVariants = filterByCategory(currentSubCat);
          if (visibleVariants.length === 0) visibleVariants = relevantVariants;
        }

        // Selected variant in this family
        let selectedId = selectedVariantPerFamily[fam.familyId + '_' + mode];
        if (!selectedId || !visibleVariants.some(v => v.id === selectedId)) {
          // Pick active variant if any, or first
          const activeM = visibleVariants.find(v => modelMap[v.id]?.is_active);
          selectedId = (activeM || visibleVariants[0]).id;
          selectedVariantPerFamily[fam.familyId + '_' + mode] = selectedId;
        }

        const currentModel = modelMap[selectedId] || modelMap[visibleVariants[0].id];
        if (!currentModel) return null;

        const statusText = currentModel.is_active ? 'Active' : currentModel.is_disabled ? 'Unavailable' : '';
        const statusClass = currentModel.is_active ? 'active' : currentModel.is_disabled ? 'unavailable' : '';

        const actionHtml = renderModelActionsHtml(currentModel);

        const card = document.createElement('div');
        card.className = `model-family-card${mode === 'available' ? ' compact' : ''}${currentModel.is_active ? ' is-active-card' : ''}`;

        // 2-layer category row if applicable
        let layer1Html = '';
        if (isMultiLayer) {
          layer1Html = `
            <div class="model-variant-selector-row">
              <span class="model-variant-selector-label">Language</span>
              <div class="model-variant-segmented-btn-group">
                ${hasEn ? `<button type="button" class="model-variant-btn ${currentSubCat === 'en' ? 'active' : ''}" data-cat="en">English</button>` : ''}
                ${hasMalayalam ? `<button type="button" class="model-variant-btn ${currentSubCat === 'malayalam' ? 'active' : ''}" data-cat="malayalam">Malayalam</button>` : ''}
                ${hasMulti ? `<button type="button" class="model-variant-btn ${currentSubCat === 'multi' ? 'active' : ''}" data-cat="multi">Multilingual</button>` : ''}
              </div>
            </div>
          `;
        }

        // Layer 2 / single-layer variants row
        let layer2Html = '';
        if (visibleVariants.length > 1 || isMultiLayer) {
          layer2Html = `
            <div class="model-variant-selector-row">
              ${isMultiLayer ? `<span class="model-variant-selector-label">Size</span>` : ''}
              <div class="model-variant-segmented-btn-group layer2-btn-group">
                ${visibleVariants.map(v => {
                  const isSelected = v.id === currentModel.id;
                  const mInstance = modelMap[v.id];
                  const isActive = mInstance?.is_active;
                  const dotBadge = mode === 'downloaded' && isActive ? ' • Active' : '';
                  // Clean variant label for display (e.g. Tiny instead of Tiny (EN))
                  const cleanLabel = isMultiLayer ? v.label.replace(/\s*\((EN|Multi)\)/i, '') : v.label;
                  return `
                    <button type="button" class="model-variant-btn ${isSelected ? 'active' : ''}" data-id="${v.id}">
                      ${cleanLabel}${dotBadge}
                    </button>
                  `;
                }).join('')}
              </div>
            </div>
          `;
        }

        const gemmaLang = cfg?.gemma_audio_language || 'auto';
        const gemmaManglish = cfg?.gemma_audio_manglish || false;
        const gemmaOptionsHtml = (fam.familyId === 'gemma4-audio' && mode === 'downloaded') ? `
          <div class="gemma-options-row" style="padding-top: 10px; border-top: 1px solid var(--border); display: flex; flex-direction: row; flex-wrap: wrap; gap: 20px; align-items: center; justify-content: flex-start;">
            <div class="model-variant-selector-row" style="margin: 0;">
              <span class="model-variant-selector-label" style="min-width: auto;">Language</span>
              <select id="gemmaAudioLangSelect" style="background: var(--bg-elevated, #1a1a1a); color: var(--text-primary, #fff); border: 1px solid var(--border); border-radius: 8px; padding: 6px 10px; font-size: 12.5px; cursor: pointer; outline: none;">
                ${GEMMA_AUDIO_LANGUAGES.map(l => `<option value="${escapeHtml(l.value)}" ${gemmaLang === l.value ? 'selected' : ''}>${escapeHtml(l.label)}</option>`).join('')}
              </select>
            </div>
            <div class="model-variant-selector-row" style="margin: 0; gap: 10px;">
              <span class="model-variant-selector-label" style="min-width: auto;" title="Write Malayalam speech in Latin/English script (Manglish)">Manglish</span>
              <label class="toggle-switch" title="Write Malayalam speech in Latin/English script (Manglish)">
                <input type="checkbox" id="gemmaAudioManglishToggle" ${gemmaManglish ? 'checked' : ''}>
                <span class="toggle-track"></span>
              </label>
            </div>
          </div>
        ` : '';

        const indicMode = cfg?.indic_transcribe_mode || 'multilingual';
        const indicLang = cfg?.indic_transcribe_language || 'hi';
        const isIndicTranscribeFam = fam.familyId === 'indic-transcribe-core' || fam.familyId === 'indic-transcribe-flex';
        const indicOptionsHtml = (isIndicTranscribeFam && mode === 'downloaded') ? `
          <div class="gemma-options-row indic-options-row" style="padding-top: 10px; border-top: 1px solid var(--border); display: flex; flex-direction: row; flex-wrap: wrap; gap: 16px; align-items: center; justify-content: flex-start;">
            <div class="model-variant-selector-row" style="margin: 0;">
              <span class="model-variant-selector-label" style="min-width: auto;">Mode</span>
              <select class="indicTranscribeModeSelect" style="background: var(--bg-elevated, #1a1a1a); color: var(--text-primary, #fff); border: 1px solid var(--border); border-radius: 8px; padding: 6px 10px; font-size: 12.5px; cursor: pointer; outline: none;">
                <option value="multilingual" ${indicMode === 'multilingual' ? 'selected' : ''}>Multilingual (Auto)</option>
                <option value="single" ${indicMode === 'single' ? 'selected' : ''}>Single Language</option>
                <option value="code_mixed" ${indicMode === 'code_mixed' ? 'selected' : ''}>Code-Mixed</option>
              </select>
            </div>
            <div class="model-variant-selector-row indicLangRow" style="margin: 0; ${indicMode === 'multilingual' ? 'display: none;' : ''}">
              <span class="model-variant-selector-label" style="min-width: auto;">Language</span>
              <select class="indicTranscribeLangSelect" style="background: var(--bg-elevated, #1a1a1a); color: var(--text-primary, #fff); border: 1px solid var(--border); border-radius: 8px; padding: 6px 10px; font-size: 12.5px; cursor: pointer; outline: none;">
                ${indicMode === 'code_mixed' ? `<option value="auto" ${indicLang === 'auto' ? 'selected' : ''}>Auto-Detect</option>` : ''}
                ${INDIC_TRANSCRIBE_LANGUAGES.map(l => `<option value="${escapeHtml(l.value)}" ${indicLang === l.value ? 'selected' : ''}>${escapeHtml(l.label)}</option>`).join('')}
              </select>
            </div>
          </div>
        ` : '';

        const tinyASRSpoken = (Array.isArray(cfg?.tinyasr_spoken_languages) && cfg.tinyasr_spoken_languages.length > 0)
          ? cfg.tinyasr_spoken_languages
          : ['en', 'ml'];
        const tinyASRLabelMap = Object.fromEntries(TINYASR_LANGUAGES.map(l => [l.value, l.label]));
        const tinyASRAvailableToAdd = TINYASR_LANGUAGES.filter(l => l.value !== 'auto' && !tinyASRSpoken.includes(l.value));
        const hasENML = tinyASRSpoken.includes('en') && tinyASRSpoken.includes('ml');
        const tinyASRHint = tinyASRSpoken.length === 1
          ? `Locked to ${tinyASRLabelMap[tinyASRSpoken[0]] || tinyASRSpoken[0]} (zero misdetection)`
          : (hasENML ? 'Auto-detects only these languages + Native Manglish code-mixing' : 'Auto-detects strictly within these languages (never downloads others)');
        const tinyASROptionsHtml = (fam.familyId === 'telegram-tinyasr' && mode === 'downloaded') ? `
          <div class="gemma-options-row tinyasr-options-row" style="padding-top: 10px; border-top: 1px solid var(--border); display: flex; flex-direction: column; gap: 8px; align-items: flex-start;">
            <div style="display: flex; flex-wrap: wrap; gap: 8px; align-items: center; width: 100%;">
              <span class="model-variant-selector-label" style="min-width: auto;">Languages You Speak</span>
              <div class="tinyASRSpokenChips" style="display: flex; flex-wrap: wrap; gap: 6px; align-items: center;">
                ${tinyASRSpoken.map(code => `
                  <span class="tinyasr-lang-chip" data-lang="${escapeHtml(code)}" style="display: inline-flex; align-items: center; gap: 5px; background: var(--bg-elevated, #1a1a1a); color: var(--text-primary, #fff); border: 1px solid var(--border); border-radius: 999px; padding: 3px 9px; font-size: 12px;">
                    <span>${escapeHtml(tinyASRLabelMap[code] || code)}</span>
                    ${tinyASRSpoken.length > 1 ? `<button type="button" class="tinyasr-chip-remove" data-lang="${escapeHtml(code)}" title="Remove" style="background: none; border: none; color: var(--text-secondary, #aaa); cursor: pointer; padding: 0 2px; font-size: 13px; line-height: 1;">&times;</button>` : ''}
                  </span>
                `).join('')}
              </div>
              <select class="tinyASRAddLangSelect" style="background: var(--bg-elevated, #1a1a1a); color: var(--text-primary, #fff); border: 1px solid var(--border); border-radius: 8px; padding: 4px 8px; font-size: 12px; cursor: pointer; outline: none;">
                <option value="">+ Add language…</option>
                ${tinyASRAvailableToAdd.map(l => `<option value="${escapeHtml(l.value)}">${escapeHtml(l.label)}</option>`).join('')}
              </select>
              <button type="button" class="tinyASRManageLangBtn" style="background: var(--accent-soft); color: var(--text-primary); border: 1px solid var(--border); border-radius: 8px; padding: 4px 10px; font-size: 12px; font-weight: 600; cursor: pointer;">Choose…</button>
            </div>
            <div style="display: flex; flex-wrap: wrap; gap: 12px; align-items: center; justify-content: space-between; width: 100%;">
              <div style="font-size: 11.5px; color: var(--text-secondary, #999);">${escapeHtml(tinyASRHint)}</div>
              ${tinyASRSpoken.includes('ml') ? `
                <div style="display: inline-flex; align-items: center; gap: 8px;">
                  <span class="model-variant-selector-label" style="min-width: auto; font-size: 12px;" title="Output Malayalam speech in natural WhatsApp-style Latin letters (Manglish)">Manglish</span>
                  <label class="toggle-switch" title="Write Malayalam speech in natural conversational Latin letters (Manglish)">
                    <input type="checkbox" class="tinyASRManglishToggle" ${cfg?.manglish_enabled ? 'checked' : ''} />
                    <span class="toggle-slider"></span>
                  </label>
                </div>
              ` : ''}
            </div>
          </div>
        ` : '';

        card.innerHTML = `
          <div class="model-family-header">
            <div class="model-family-identity">
              <div class="model-provider-icon ${fam.iconClass}">
                ${MODEL_FAMILY_ICONS[fam.iconKey] || ''}
              </div>
              <div class="model-family-title-wrap">
                <div class="model-family-name-row">
                  <span class="model-family-name">${fam.name}</span>
                  <span class="model-family-provider-tag">${fam.provider}</span>
                  ${langSupport.badge ? `<span class="model-family-provider-tag" style="${langSupport.supported.length === 0 ? 'color:#f59e0b;border-color:rgba(245,158,11,0.35);' : (langSupport.all && spokenLangs.length >= 2 ? 'color:#22c55e;border-color:rgba(34,197,94,0.35);' : '')}">${escapeHtml(langSupport.badge)}</span>` : ''}
                  <span class="model-status-pill ${statusClass}" style="${statusText ? '' : 'display: none;'}">${statusText}</span>
                </div>
                <div class="model-family-desc">${fam.description}</div>
              </div>
            </div>
          </div>

          <div class="model-variant-selector-wrapper">
            ${(layer1Html || layer2Html) ? `<div class="model-variant-toolbar">${layer1Html}${layer2Html}</div>` : ''}
            ${gemmaOptionsHtml}
            ${indicOptionsHtml}
            ${tinyASROptionsHtml}

            <div class="model-variant-details-bar">
              <div class="model-variant-meta">
                ${renderModelMetaHtml(currentModel)}
              </div>
              <div class="model-variant-actions">
                ${actionHtml}
              </div>
            </div>
          </div>
        `;

        // Update card content in-place without tearing down DOM
        const updateCardView = () => {
          // Re-calculate visible variants for currentSubCat
          let vis = relevantVariants;
          if (isMultiLayer) {
            vis = filterByCategory(currentSubCat);
            if (vis.length === 0) vis = relevantVariants;
          }

          // Active variant
          let selId = selectedVariantPerFamily[fam.familyId + '_' + mode];
          if (!selId || !vis.some(v => v.id === selId)) {
            const activeM = vis.find(v => modelMap[v.id]?.is_active);
            selId = (activeM || vis[0]).id;
            selectedVariantPerFamily[fam.familyId + '_' + mode] = selId;
          }

          const model = modelMap[selId] || modelMap[vis[0].id];
          if (!model) return;

          // Update card active highlight & pill
          card.classList.toggle('is-active-card', Boolean(model.is_active));
          const pill = card.querySelector('.model-status-pill');
          if (pill) {
            const sText = model.is_active ? 'Active' : model.is_disabled ? 'Unavailable' : '';
            const sClass = model.is_active ? 'active' : model.is_disabled ? 'unavailable' : '';
            pill.className = `model-status-pill ${sClass}`;
            pill.textContent = sText;
            pill.style.display = sText ? '' : 'none';
          }

          // Update Layer 1 buttons active state
          card.querySelectorAll('.model-variant-btn[data-cat]').forEach(b => {
            b.classList.toggle('active', b.dataset.cat === currentSubCat);
          });

          // Update Layer 2 buttons: if options changed, re-render Layer 2
          const layer2Group = card.querySelector('.layer2-btn-group');
          if (layer2Group) {
            layer2Group.innerHTML = vis.map(v => {
              const isSelected = v.id === model.id;
              const mInstance = modelMap[v.id];
              const isActive = mInstance?.is_active;
              const dotBadge = mode === 'downloaded' && isActive ? ' • Active' : '';
              const cleanLabel = isMultiLayer ? v.label.replace(/\s*\((EN|Multi)\)/i, '') : v.label;
              return `
                <button type="button" class="model-variant-btn ${isSelected ? 'active' : ''}" data-id="${v.id}">
                  ${cleanLabel}${dotBadge}
                </button>
              `;
            }).join('');

            layer2Group.querySelectorAll('.model-variant-btn[data-id]').forEach(btn => {
              btn.onclick = (e) => {
                e.stopPropagation();
                selectedVariantPerFamily[fam.familyId + '_' + mode] = btn.dataset.id;
                updateCardView();
              };
            });
          }

          // Update details bar meta
          const metaContainer = card.querySelector('.model-variant-meta');
          if (metaContainer) {
            metaContainer.style.opacity = '0.5';
            metaContainer.innerHTML = renderModelMetaHtml(model);
            requestAnimationFrame(() => { metaContainer.style.opacity = '1'; });
          }

          // Update actions
          const actionsContainer = card.querySelector('.model-variant-actions');
          if (actionsContainer) {
            actionsContainer.innerHTML = renderModelActionsHtml(model);
            bindActionButtons();
          }
        };

        const bindActionButtons = () => {
          card.querySelectorAll('.download-btn').forEach(btn => {
            btn.onclick = async (e) => {
              e.stopPropagation();
              btn.disabled = true;
              btn.textContent = 'Starting...';
              await window.go.main.SettingsApp.DownloadModel(btn.dataset.id);
              renderModels();
            };
          });

          card.querySelectorAll('.activate-btn').forEach(btn => {
            btn.onclick = async (e) => {
              e.stopPropagation();
              btn.disabled = true;
              btn.textContent = 'Activating...';
              try {
                await window.go.main.SettingsApp.SetActiveModel(btn.dataset.id);
                window.dispatchEvent(new CustomEvent('active-model-changed'));
              } catch (err) {
                showToast(String(err), 'error');
              }
              renderModels();
            };
          });

          card.querySelectorAll('.delete-btn').forEach(btn => {
            btn.onclick = async (e) => {
              e.stopPropagation();
              const filename = btn.dataset.filename;
              showCustomConfirm({
                title: 'Delete Model',
                message: `Are you sure you want to delete this model?`,
                confirmText: 'Delete',
                onConfirm: async () => {
                  btn.disabled = true;
                  btn.textContent = 'Deleting...';
                  try {
                    await window.go.main.SettingsApp.DeleteModel(filename);
                  } catch (err) {
                    showToast(String(err), 'error');
                  }
                  renderModels();
                }
              });
            };
          });
        };

        // Sub-category layer click handler
        card.querySelectorAll('.model-variant-btn[data-cat]').forEach(btn => {
          btn.onclick = (e) => {
            e.stopPropagation();
            currentSubCat = btn.dataset.cat;
            selectedSubCategoryPerFamily[fam.familyId + '_' + mode] = currentSubCat;
            delete selectedVariantPerFamily[fam.familyId + '_' + mode];
            updateCardView();
          };
        });

        // Variant selector click handler
        card.querySelectorAll('.model-variant-btn[data-id]').forEach(btn => {
          btn.onclick = (e) => {
            e.stopPropagation();
            selectedVariantPerFamily[fam.familyId + '_' + mode] = btn.dataset.id;
            updateCardView();
          };
        });

        bindActionButtons();

        const gemmaLangSelect = card.querySelector('#gemmaAudioLangSelect');
        if (gemmaLangSelect) {
          gemmaLangSelect.onchange = async (e) => {
            e.stopPropagation();
            if (window.go?.main?.SettingsApp?.SetGemmaAudioLanguage) {
              await window.go.main.SettingsApp.SetGemmaAudioLanguage(gemmaLangSelect.value);
              showToast(`Gemma Direct Audio language set to ${gemmaLangSelect.options[gemmaLangSelect.selectedIndex]?.text || gemmaLangSelect.value}`, 'success', 2000);
            }
          };
        }

        const gemmaManglishToggle = card.querySelector('#gemmaAudioManglishToggle');
        if (gemmaManglishToggle) {
          gemmaManglishToggle.onchange = async (e) => {
            e.stopPropagation();
            if (window.go?.main?.SettingsApp?.SetGemmaAudioManglish) {
              await window.go.main.SettingsApp.SetGemmaAudioManglish(gemmaManglishToggle.checked);
              showToast(`Gemma Direct Audio Manglish ${gemmaManglishToggle.checked ? 'enabled' : 'disabled'}`, 'success', 2000);
            }
          };
        }

        const indicModeSelect = card.querySelector('.indicTranscribeModeSelect');
        const indicLangRow = card.querySelector('.indicLangRow');
        const indicLangSelect = card.querySelector('.indicTranscribeLangSelect');
        if (indicModeSelect) {
          indicModeSelect.onchange = async (e) => {
            e.stopPropagation();
            const newMode = indicModeSelect.value;
            if (indicLangRow) {
              indicLangRow.style.display = newMode === 'multilingual' ? 'none' : '';
            }
            if (indicLangSelect && newMode === 'single' && indicLangSelect.value === 'auto') {
              indicLangSelect.value = 'hi';
              if (window.go?.main?.SettingsApp?.SetIndicTranscribeLanguage) {
                await window.go.main.SettingsApp.SetIndicTranscribeLanguage('hi');
              }
            }
            if (window.go?.main?.SettingsApp?.SetIndicTranscribeMode) {
              await window.go.main.SettingsApp.SetIndicTranscribeMode(newMode);
              showToast(`Indic-Transcribe mode set to ${indicModeSelect.options[indicModeSelect.selectedIndex]?.text || newMode}`, 'success', 2000);
            }
          };
        }
        if (indicLangSelect) {
          indicLangSelect.onchange = async (e) => {
            e.stopPropagation();
            if (window.go?.main?.SettingsApp?.SetIndicTranscribeLanguage) {
              await window.go.main.SettingsApp.SetIndicTranscribeLanguage(indicLangSelect.value);
              showToast(`Indic-Transcribe language set to ${indicLangSelect.options[indicLangSelect.selectedIndex]?.text || indicLangSelect.value}`, 'success', 2000);
            }
          };
        }

        const saveTinyASRSpoken = async (nextLangs, toastMsg) => {
          if (window.go?.main?.SettingsApp?.SetTinyASRSpokenLanguages) {
            const updated = await window.go.main.SettingsApp.SetTinyASRSpokenLanguages(nextLangs);
            if (cfg) {
              cfg.tinyasr_spoken_languages = updated || nextLangs;
              cfg.tinyasr_language = 'auto';
            }
            showToast(toastMsg, 'success', 2000);
            renderModels();
          }
        };

        const tinyASRAddSelect = card.querySelector('.tinyASRAddLangSelect');
        if (tinyASRAddSelect) {
          tinyASRAddSelect.onchange = async (e) => {
            e.stopPropagation();
            const val = tinyASRAddSelect.value;
            if (!val) return;
            const next = Array.from(new Set([...tinyASRSpoken, val]));
            const label = tinyASRAddSelect.options[tinyASRAddSelect.selectedIndex]?.text || val;
            await saveTinyASRSpoken(next, `Added ${label} to TinyASR spoken languages`);
          };
        }

        const tinyASRManglishToggle = card.querySelector('.tinyASRManglishToggle');
        if (tinyASRManglishToggle) {
          tinyASRManglishToggle.onchange = async (e) => {
            e.stopPropagation();
            if (window.go?.main?.SettingsApp?.SetManglishEnabled) {
              await window.go.main.SettingsApp.SetManglishEnabled(tinyASRManglishToggle.checked);
              if (cfg) cfg.manglish_enabled = tinyASRManglishToggle.checked;
              showToast(`Manglish ${tinyASRManglishToggle.checked ? 'enabled' : 'disabled'}`, 'success', 1800);
            }
          };
        }

        const tinyASRManageBtn = card.querySelector('.tinyASRManageLangBtn');
        if (tinyASRManageBtn) {
          tinyASRManageBtn.onclick = (e) => {
            e.stopPropagation();
            openSpokenLanguagesModal({
              initialSelected: tinyASRSpoken,
              allowCancel: true,
              onSaved: () => renderModels()
            });
          };
        }

        card.querySelectorAll('.tinyasr-chip-remove').forEach(btn => {
          btn.onclick = async (e) => {
            e.stopPropagation();
            const code = btn.getAttribute('data-lang');
            const next = tinyASRSpoken.filter(c => c !== code);
            if (next.length === 0) return;
            await saveTinyASRSpoken(next, `Removed ${tinyASRLabelMap[code] || code} from TinyASR spoken languages`);
          };
        });

        return card;
      };

      // ── RENDER TOP: DOWNLOADED MODELS ─────────────────────────────────────
      // 1. Downloaded Speech to Text
      let sttDownloadedCount = 0;
      MODEL_FAMILIES_DEF.filter(f => f.type === 'whisper').forEach(fam => {
        const card = renderFamilyCard(fam, 'downloaded');
        if (card) {
          modelsDownloadedSTT?.appendChild(card);
          sttDownloadedCount++;
        }
      });
      if (sttDownloadedCount === 0 && modelsDownloadedSTT) {
        modelsDownloadedSTT.innerHTML = `<div style="font-size: 13px; color: var(--text-muted); padding: 10px 0;">No speech to text models downloaded yet. Choose one below to download.</div>`;
      }

      // 2. Downloaded Text Refinement
      let llmDownloadedCount = 0;
      MODEL_FAMILIES_DEF.filter(f => f.type === 'llm').forEach(fam => {
        const card = renderFamilyCard(fam, 'downloaded');
        if (card) {
          modelsDownloadedLLM?.appendChild(card);
          llmDownloadedCount++;
        }
      });
      if (llmDownloadedCount === 0 && modelsDownloadedLLM) {
        modelsDownloadedLLM.innerHTML = `<div style="font-size: 13px; color: var(--text-muted); padding: 10px 0;">No text refinement models downloaded yet. Choose one below to download.</div>`;
      }

      // ── RENDER BOTTOM: AVAILABLE TO DOWNLOAD ──────────────────────────────
      // 1. Available Speech to Text
      let sttAvailableCount = 0;
      MODEL_FAMILIES_DEF.filter(f => f.type === 'whisper').forEach(fam => {
        const card = renderFamilyCard(fam, 'available');
        if (card) {
          modelsAvailableSTT?.appendChild(card);
          sttAvailableCount++;
        }
      });
      if (sttAvailableCount === 0 && modelsAvailableSTT) {
        modelsAvailableSTT.innerHTML = `<div style="font-size: 13px; color: var(--text-muted); padding: 10px 0;">All speech to text models are downloaded.</div>`;
      }

      // 2. Available Text Refinement
      let llmAvailableCount = 0;
      MODEL_FAMILIES_DEF.filter(f => f.type === 'llm').forEach(fam => {
        const card = renderFamilyCard(fam, 'available');
        if (card) {
          modelsAvailableLLM?.appendChild(card);
          llmAvailableCount++;
        }
      });
      if (llmAvailableCount === 0 && modelsAvailableLLM) {
        modelsAvailableLLM.innerHTML = `<div style="font-size: 13px; color: var(--text-muted); padding: 10px 0;">All text refinement models are downloaded.</div>`;
      }

    } catch (err) {
      console.error('Could not render model catalog:', err);
      const errorMessage = `<div style="font-size: 13px; color: var(--text-muted); padding: 10px 0;">Could not load models. Reopen this page to retry.</div>`;
      if (modelsAvailableLLM) modelsAvailableLLM.innerHTML = errorMessage;
      if (modelsAvailableSTT) modelsAvailableSTT.innerHTML = errorMessage;
    }
  };

  latestRenderModels = renderModels;

  if (!modelsEventsRegistered && window.runtime?.EventsOn) {
    modelsEventsRegistered = true;
    window.addEventListener('localflow:spoken-languages-updated', () => {
      if (latestRenderModels) latestRenderModels();
    });
    window.runtime.EventsOn('model-download-progress', (id, percent, speed, eta) => {
      const fill = document.getElementById(`bar-${id}`);
      const txt = document.getElementById(`text-${id}`);
      if (fill && txt) {
        fill.style.width = `${percent}%`;
        if (speed && eta) {
          txt.textContent = `Downloading... ${percent}% (${speed}, ETA: ${eta})`;
        } else {
          txt.textContent = `Downloading... ${percent}%`;
        }
      }
    });

    window.runtime.EventsOn('model-download-done', () => {
      if (latestRenderModels) latestRenderModels();
    });

    window.runtime.EventsOn('model-download-error', (id, errMsg) => {
      showToast(`Download failed for ${id}: ${errMsg}`, 'error');
      if (latestRenderModels) latestRenderModels();
    });
  }

  await renderModels();
}

export async function setupOnboarding() {
  const overlay = document.getElementById('onboardingOverlay');
  const card = document.getElementById('onboardingCard');
  if (!overlay || !card) return;

  if (!window.go?.main?.SettingsApp) return;

  const isCompleted = await window.go.main.SettingsApp.IsSetupCompleted();
  if (isCompleted) {
    return;
  }

  // Show overlay
  overlay.classList.add('active');

  const showScreen1 = () => {
    card.innerHTML = `
      <h2 class="onboarding-title">Setting Up LocalFlow</h2>
      <p class="onboarding-desc">We are downloading the default speech recognition model and local typography so the application can operate 100% offline with complete privacy.</p>
      <div class="onboarding-progress-container">
        <div class="onboarding-progress-bar-bg">
          <div class="onboarding-progress-bar-fill" id="setupBar" style="width: 0%"></div>
        </div>
        <div class="onboarding-progress-status" id="setupStatus">Initializing...</div>
      </div>
    `;

    // Start download
    window.go.main.SettingsApp.DownloadEssentialAssets();

    window.runtime.EventsOn('setup-progress', (percent, statusText) => {
      const bar = document.getElementById('setupBar');
      const status = document.getElementById('setupStatus');
      if (bar) bar.style.width = `${percent}%`;
      if (status) status.textContent = statusText;
    });

    window.runtime.EventsOn('setup-error', (errMsg) => {
      const status = document.getElementById('setupStatus');
      if (status) {
        status.style.color = '#ef4444';
        status.textContent = `Error: ${errMsg}`;
      }
    });

    window.runtime.EventsOn('setup-done', () => {
      setTimeout(showScreen2, 800);
    });
  };

  const showScreen2 = () => {
    card.innerHTML = `
      <h2 class="onboarding-title">Welcome to LocalFlow</h2>
      <p class="onboarding-desc">Your transcripts and recordings stay securely on your device. Let's start by getting to know you. What should we call you?</p>
      <div class="onboarding-input-container">
        <input type="text" id="usernameInput" class="onboarding-input" placeholder="Your Name" />
      </div>
      <button id="nextBtn" class="onboarding-btn" disabled>Continue</button>
    `;

    const input = document.getElementById('usernameInput');
    const btn = document.getElementById('nextBtn');

    input.focus();
    input.oninput = () => {
      btn.disabled = input.value.trim().length === 0;
    };

    btn.onclick = async () => {
      const name = input.value.trim();
      btn.disabled = true;
      btn.textContent = 'Saving...';
      await window.go.main.SettingsApp.SetProfileName(name);
      showScreen3();
    };
  };

  const showScreen3 = async () => {
    // Load config keybind names dynamically
    const cfg = await window.go.main.SettingsApp.GetConfig();
    const k1 = cfg.keybind1_name || 'Ctrl';
    const k2 = cfg.keybind2_name || 'Win';

    card.innerHTML = `
      <h2 class="onboarding-title">All Ready!</h2>
      <p class="onboarding-desc">Press and hold this shortcut combination while speaking, then release to instantly dictate directly into any active input.</p>
      <div class="onboarding-keybind-demo">
        <kbd>${k1}</kbd> <span>+</span> <kbd>${k2}</kbd>
      </div>
      <button id="finishBtn" class="onboarding-btn">Get Started</button>
    `;

    const btn = document.getElementById('finishBtn');
    btn.onclick = () => {
      overlay.classList.remove('active');
      // Reload dashboard in case stats/history are present
      loadDashboard();
    };
  };

  // Start with Screen 1
  showScreen1();
}

export async function setupMicrophoneSettings() {
  const micDropdown = document.getElementById('micDropdown');
  const micLabel = document.getElementById('micLabel');
  const micMenu = document.getElementById('micDropdownMenu');
  if (!micDropdown || !micLabel || !micMenu) return;

  const trigger = micDropdown.querySelector('.dropdown-trigger');

  const mics = window.go?.main?.SettingsApp
    ? await window.go.main.SettingsApp.GetMicrophones()
    : ["Default"];

  const cfg = window.go?.main?.SettingsApp
    ? await window.go.main.SettingsApp.GetConfig()
    : null;

  let currentMic = cfg ? cfg.active_microphone : "Default";

  const renderMics = () => {
    micMenu.innerHTML = mics.map(m => `
      <div class="dropdown-item ${m === currentMic ? 'active' : ''}" data-value="${m}">${m}</div>
    `).join('');

    const items = micMenu.querySelectorAll('.dropdown-item');
    items.forEach(item => {
      item.addEventListener('click', async (e) => {
        e.stopPropagation();
        currentMic = item.getAttribute('data-value');
        micLabel.textContent = currentMic;
        micDropdown.classList.remove('open');
        renderMics();

        if (window.go?.main?.SettingsApp) {
          await window.go.main.SettingsApp.SetMicrophone(currentMic);
        }
      });
    });
  };

  micLabel.textContent = currentMic;
  renderMics();

  trigger.addEventListener('click', (e) => {
    e.stopPropagation();
    micDropdown.classList.toggle('open');
    const audioDropdown = document.getElementById('audioRetentionDropdown');
    const transDropdown = document.getElementById('transcriptionRetentionDropdown');
    if (audioDropdown) audioDropdown.classList.remove('open');
    if (transDropdown) transDropdown.classList.remove('open');
  });

  document.addEventListener('click', () => {
    micDropdown.classList.remove('open');
  });
}

export async function setupDictionary() {
  const input = document.getElementById('dictWordInput');
  const addBtn = document.getElementById('addDictWordBtn');
  const container = document.getElementById('dictWordsList');
  const tokenBadge = document.getElementById('dictTokenBadge');
  const tokenProgress = document.getElementById('dictTokenProgress');
  if (!input || !addBtn || !container) return;

  const estimateTokens = (wordsArray) => {
    const text = wordsArray.join(', ');
    if (!text.trim()) return 0;
    // Estimated: 1 token is roughly 4 characters (standard tokenization estimate)
    return Math.min(224, Math.ceil(text.length / 4));
  };

  const loadWords = async () => {
    if (!window.go?.main?.SettingsApp) return;
    const words = await window.go.main.SettingsApp.GetDictionaryWords() || [];
    
    // Update token usage UI
    const tokens = estimateTokens(words);
    if (tokenBadge) {
      tokenBadge.textContent = `${tokens} / 224 tokens`;
    }
    if (tokenProgress) {
      const percentage = (tokens / 224) * 100;
      tokenProgress.style.width = `${percentage}%`;
      // Color coded thresholds
      if (percentage > 90) {
        tokenProgress.style.background = '#ef4444'; // Red if near limit
      } else if (percentage > 70) {
        tokenProgress.style.background = '#f59e0b'; // Amber
      } else {
        tokenProgress.style.background = 'var(--accent)'; // Cyan/Green
      }
    }

    container.innerHTML = '';
    if (words.length === 0) {
      container.innerHTML = '<div style="padding: 24px; text-align: center; font-size: 13px; color: var(--text-muted); font-style: italic; width: 100%;">No custom vocabulary added yet. Type a term above to teach Whisper!</div>';
      return;
    }
    words.forEach(word => {
      const chip = document.createElement('div');
      chip.className = 'dict-chip';
      chip.innerHTML = `
        <span class="dict-chip-text" title="${escapeHtml(word)}">${escapeHtml(word)}</span>
        <button class="dict-chip-delete-btn" title="Remove keyword">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5"><line x1="18" y1="6" x2="6" y2="18"></line><line x1="6" y1="6" x2="18" y2="18"></line></svg>
        </button>
      `;
      chip.querySelector('.dict-chip-delete-btn').onclick = async (e) => {
        e.stopPropagation();
        await window.go.main.SettingsApp.DeleteDictionaryWord(word);
        loadWords();
      };
      container.appendChild(chip);
    });
  };

  const escapeHtml = (val = '') => {
    return String(val)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#039;');
  };

  addBtn.onclick = async () => {
    const word = input.value.trim();
    if (!word) {
      input.classList.add('brutal-input-error');
      input.placeholder = "Please enter a word first!";
      input.focus();
      setTimeout(() => {
        input.classList.remove('brutal-input-error');
        input.placeholder = "Add a custom word or phrase...";
      }, 1500);
      return;
    }
    if (window.go?.main?.SettingsApp) {
      await window.go.main.SettingsApp.AddDictionaryWord(word);
      input.value = '';
      loadWords();
    }
  };

  input.onkeydown = async (e) => {
    if (e.key === 'Enter') {
      addBtn.click();
    }
  };

  loadWords();

  // Self-Learning Personalization controls & learned rules list
  const selfLearnToggle = document.getElementById('selfLearningToggle');
  const clearLearnedBtn = document.getElementById('clearLearnedBtn');
  const learnedList = document.getElementById('learnedCorrectionsList');

  const loadLearned = async () => {
    if (!learnedList || !window.go?.main?.SettingsApp?.GetLearnedCorrections) return;
    try {
      const cfg = await window.go.main.SettingsApp.GetConfig();
      if (selfLearnToggle) selfLearnToggle.checked = cfg.self_learning_enabled !== false;
      const items = (await window.go.main.SettingsApp.GetLearnedCorrections()) || [];
      learnedList.innerHTML = '';
      if (items.length === 0) {
        learnedList.innerHTML = '<div style="padding: 14px; text-align: center; font-size: 12px; color: var(--text-muted); font-style: italic;">No learned corrections yet. Edit any pasted text or history entry and LocalFlow will learn automatically.</div>';
        return;
      }
      items.forEach(item => {
        const row = document.createElement('div');
        row.style.cssText = 'display:flex;align-items:center;justify-content:space-between;gap:10px;padding:8px 12px;border-radius:8px;background:var(--bg-elevated,rgba(255,255,255,0.03));border:1px solid var(--border);font-size:12px;';
        const scope = item.prev_word || item.next_word
          ? `Context (${item.prev_word || '*'} _ ${item.next_word || '*'})`
          : (item.app_category ? item.app_category.toUpperCase() : 'Global');
        row.innerHTML = `
          <div style="display:flex;align-items:center;gap:8px;min-width:0;flex:1;">
            <span style="color:var(--text-muted);text-decoration:line-through;">${escapeHtml(item.wrong_display)}</span>
            <span style="opacity:0.5;">→</span>
            <strong style="color:var(--text);">${escapeHtml(item.right_text)}</strong>
            <span style="font-size:10px;padding:2px 6px;border-radius:999px;background:var(--accent-soft,rgba(249,115,22,0.14));color:var(--accent);">${escapeHtml(scope)}</span>
            <span style="font-size:10px;color:var(--text-muted);">×${item.count}</span>
          </div>
          <div style="display:flex;align-items:center;gap:8px;">
            <input type="checkbox" class="learned-rule-toggle" ${item.auto_apply ? 'checked' : ''} title="Auto-apply this correction" />
            <button class="dict-chip-delete-btn learned-rule-del" title="Delete rule" style="width:20px;height:20px;">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5"><line x1="18" y1="6" x2="6" y2="18"></line><line x1="6" y1="6" x2="18" y2="18"></line></svg>
            </button>
          </div>
        `;
        row.querySelector('.learned-rule-toggle').onchange = async (e) => {
          await window.go.main.SettingsApp.ToggleLearnedCorrection(item.id, e.target.checked);
        };
        row.querySelector('.learned-rule-del').onclick = async () => {
          await window.go.main.SettingsApp.DeleteLearnedCorrection(item.id);
          loadLearned();
        };
        learnedList.appendChild(row);
      });
    } catch (_) {}
  };

  if (selfLearnToggle && window.go?.main?.SettingsApp?.SetSelfLearning) {
    selfLearnToggle.onchange = async () => {
      await window.go.main.SettingsApp.SetSelfLearning(selfLearnToggle.checked);
    };
  }
  if (clearLearnedBtn && window.go?.main?.SettingsApp?.ClearLearnedCorrections) {
    clearLearnedBtn.onclick = async () => {
      await window.go.main.SettingsApp.ClearLearnedCorrections();
      loadLearned();
    };
  }
  if (!window.__lfLearnedFocusBound) {
    window.__lfLearnedFocusBound = true;
    window.addEventListener('focus', () => {
      loadLearned();
    });
  }
  loadLearned();

  // Voice Snippets & Macros controls
  const snipTriggerInput = document.getElementById('snippetTriggerInput');
  const snipExpansionInput = document.getElementById('snippetExpansionInput');
  const addSnippetBtn = document.getElementById('addSnippetBtn');
  const snippetsList = document.getElementById('voiceSnippetsList');

  const loadSnippets = async () => {
    if (!snippetsList || !window.go?.main?.SettingsApp?.GetVoiceSnippets) return;
    try {
      const items = (await window.go.main.SettingsApp.GetVoiceSnippets()) || [];
      snippetsList.innerHTML = '';
      if (items.length === 0) {
        snippetsList.innerHTML = '<div style="padding: 14px; text-align: center; font-size: 12px; color: var(--text-muted); font-style: italic;">No voice snippets yet. Add a trigger like &ldquo;my email&rdquo; or &ldquo;my calendly&rdquo; above.</div>';
        return;
      }
      items.forEach(item => {
        const row = document.createElement('div');
        row.style.cssText = 'display:flex;align-items:center;justify-content:space-between;gap:10px;padding:8px 12px;border-radius:8px;background:var(--bg-elevated,rgba(255,255,255,0.03));border:1px solid var(--border);font-size:12px;';
        row.innerHTML = `
          <div style="display:flex;align-items:center;gap:8px;min-width:0;flex:1;overflow:hidden;">
            <span style="font-weight:600;color:var(--accent);white-space:nowrap;">“${escapeHtml(item.trigger)}”</span>
            <span style="opacity:0.5;">→</span>
            <span style="color:var(--text);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" title="${escapeHtml(item.expansion)}">${escapeHtml(item.expansion)}</span>
          </div>
          <div style="display:flex;align-items:center;gap:8px;flex-shrink:0;">
            <label class="toggle-switch" title="Enable/Disable snippet">
              <input type="checkbox" class="snippet-toggle" ${item.enabled ? 'checked' : ''} />
              <span class="toggle-track"></span>
            </label>
            <button class="dict-chip-delete-btn snippet-del" title="Delete snippet" style="width:20px;height:20px;">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5"><line x1="18" y1="6" x2="6" y2="18"></line><line x1="6" y1="6" x2="18" y2="18"></line></svg>
            </button>
          </div>
        `;
        row.querySelector('.snippet-toggle').onchange = async (e) => {
          await window.go.main.SettingsApp.ToggleVoiceSnippet(item.id, e.target.checked);
        };
        row.querySelector('.snippet-del').onclick = async () => {
          await window.go.main.SettingsApp.DeleteVoiceSnippet(item.id);
          loadSnippets();
        };
        snippetsList.appendChild(row);
      });
    } catch (_) {}
  };

  const addSnippet = async () => {
    if (!snipTriggerInput || !snipExpansionInput || !window.go?.main?.SettingsApp?.AddVoiceSnippet) return;
    const trigger = snipTriggerInput.value.trim();
    const expansion = snipExpansionInput.value.trim();
    if (!trigger || !expansion) return;
    try {
      await window.go.main.SettingsApp.AddVoiceSnippet(trigger, expansion);
      snipTriggerInput.value = '';
      snipExpansionInput.value = '';
      snipTriggerInput.focus();
      loadSnippets();
    } catch (_) {}
  };

  if (addSnippetBtn) addSnippetBtn.onclick = addSnippet;
  if (snipExpansionInput) {
    snipExpansionInput.onkeydown = (e) => {
      if (e.key === 'Enter') addSnippet();
    };
  }
  loadSnippets();
}

export async function setupManglishPersonalization() {
  const ex1 = document.getElementById('manglishEx1');
  const ex2 = document.getElementById('manglishEx2');
  const ex3 = document.getElementById('manglishEx3');
  const ex4 = document.getElementById('manglishEx4');
  const ex5 = document.getElementById('manglishEx5');
  const saveBtn = document.getElementById('saveManglishExBtn');
  if (!saveBtn) return;

  const panel = document.getElementById('manglishPanel');
  const header = document.getElementById('manglishPanelHeader');
  const chevron = document.getElementById('manglishPanelChevron');
  if (header && panel && chevron) {
    header.onclick = () => {
      const isOpen = panel.classList.toggle('open');
      header.setAttribute('aria-expanded', isOpen ? 'true' : 'false');
      chevron.style.transform = isOpen ? 'rotate(90deg)' : 'rotate(0deg)';
    };
  }

  const cfg = window.go?.main?.SettingsApp
    ? await window.go.main.SettingsApp.GetConfig()
    : null;

  if (cfg) {
    if (ex1) ex1.value = cfg.manglish_example_1 || '';
    if (ex2) ex2.value = cfg.manglish_example_2 || '';
    if (ex3) ex3.value = cfg.manglish_example_3 || '';
    if (ex4) ex4.value = cfg.manglish_example_4 || '';
    if (ex5) ex5.value = cfg.manglish_example_5 || '';
  }

  saveBtn.onclick = async () => {
    saveBtn.disabled = true;
    saveBtn.textContent = 'Saving...';

    // Validation: make sure they type in Manglish (no Malayalam script characters)
    const inputs = [ex1, ex2, ex3, ex4, ex5];
    for (let input of inputs) {
      if (!input) continue;
      const val = input.value.trim();
      if (!val) {
        showToast("Please fill out all Manglish transcription boxes.", "warning");
        saveBtn.disabled = false;
        saveBtn.textContent = 'Save Preferences';
        input.focus();
        return;
      }
      if (/[\u0D00-\u0D7F]/.test(val)) {
        showToast("Please write in Manglish using Latin script only.", "warning");
        saveBtn.disabled = false;
        saveBtn.textContent = 'Save Preferences';
        input.focus();
        return;
      }
    }

    try {
      if (window.go?.main?.SettingsApp) {
        await window.go.main.SettingsApp.SetManglishExamples(
          ex1.value.trim(),
          ex2.value.trim(),
          ex3.value.trim(),
          ex4.value.trim(),
          ex5.value.trim()
        );
        saveBtn.textContent = 'Saved!';
        setTimeout(() => {
          saveBtn.textContent = 'Save Preferences';
          saveBtn.disabled = false;
        }, 1500);
      }
    } catch (err) {
      console.error('Failed to save Manglish examples:', err);
      saveBtn.textContent = 'Error';
      setTimeout(() => {
        saveBtn.textContent = 'Save Preferences';
        saveBtn.disabled = false;
      }, 1500);
    }
  };

  const malInput = document.getElementById('translitMalInput');
  const engInput = document.getElementById('translitEngInput');
  const addTransBtn = document.getElementById('addTranslitBtn');
  const transList = document.getElementById('translitWordsList');

  const escapeHtml = (val = '') => {
    return String(val)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#039;');
  };

  const loadMappings = async () => {
    if (!window.go?.main?.SettingsApp || !transList) return;
    const mappings = await window.go.main.SettingsApp.GetTransliterations() || [];
    transList.innerHTML = '';
    if (mappings.length === 0) {
      transList.innerHTML = '<div style="padding: 20px; text-align: center; font-size: 13px; color: var(--text-muted); font-style: italic;">No custom word mappings added yet.</div>';
      return;
    }
    mappings.forEach(m => {
      const row = document.createElement('div');
      row.className = 'dict-row-item';
      row.innerHTML = `
        <span class="dict-word-text"><strong>${escapeHtml(m.malayalam)}</strong> &rarr; ${escapeHtml(m.translit)}</span>
        <button class="dict-row-delete-btn" title="Delete mapping">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5"><line x1="18" y1="6" x2="6" y2="18"></line><line x1="6" y1="6" x2="18" y2="18"></line></svg>
        </button>
      `;
      row.querySelector('.dict-row-delete-btn').onclick = async (e) => {
        e.stopPropagation();
        await window.go.main.SettingsApp.DeleteTransliteration(m.malayalam);
        loadMappings();
      };
      transList.appendChild(row);
    });
  };

  if (addTransBtn && malInput && engInput) {
    addTransBtn.onclick = async () => {
      const malVal = malInput.value.trim();
      const engVal = engInput.value.trim();
      if (!malVal || !engVal) {
        showToast("Please enter both Malayalam word(s) and preferred transliteration.", "warning");
        return;
      }
      
      const malWords = malVal.split(',').map(w => w.trim()).filter(Boolean);
      if (malWords.length === 0) {
        showToast("Please enter at least one Malayalam word.", "warning");
        return;
      }

      for (const w of malWords) {
        if (!/[\u0D00-\u0D7F]/.test(w)) {
          showToast(`"${w}" must contain Malayalam characters.`, "warning");
          malInput.focus();
          return;
        }
      }

      if (/[\u0D00-\u0D7F]/.test(engVal)) {
        showToast("Preferred spelling must be in Latin script only.", "warning");
        engInput.focus();
        return;
      }

      if (window.go?.main?.SettingsApp) {
        for (const w of malWords) {
          await window.go.main.SettingsApp.AddTransliteration(w, engVal);
        }
        malInput.value = '';
        engInput.value = '';
        loadMappings();
      }
    };

    const handleKey = async (e) => {
      if (e.key === 'Enter') {
        addTransBtn.click();
      }
    };
    malInput.onkeydown = handleKey;
    engInput.onkeydown = handleKey;
  }

  loadMappings();
}

export async function setupBilingualRouting() {
  const toggle = document.getElementById('bilingualRoutingToggle');
  if (!toggle) return;

  const whisperDropdown = document.getElementById('bilingualWhisperDropdown');
  const whisperLabel = document.getElementById('bilingualWhisperLabel');
  const whisperMenu = document.getElementById('bilingualWhisperDropdownMenu');

  const conformerDropdown = document.getElementById('bilingualConformerDropdown');
  const conformerLabel = document.getElementById('bilingualConformerLabel');
  const conformerMenu = document.getElementById('bilingualConformerDropdownMenu');

  const whisperSelectionDiv = document.getElementById('bilingualWhisperModelSelection');
  const conformerSelectionDiv = document.getElementById('bilingualConformerModelSelection');

  const cfg = window.go?.main?.SettingsApp
    ? await window.go.main.SettingsApp.GetConfig()
    : null;

  const models = window.go?.main?.SettingsApp
    ? await window.go.main.SettingsApp.GetModelsList()
    : [];

  const updateDropdownVisibility = () => {
    const show = toggle.checked;
    if (whisperSelectionDiv) whisperSelectionDiv.style.display = show ? 'flex' : 'none';
    if (conformerSelectionDiv) conformerSelectionDiv.style.display = show ? 'flex' : 'none';
  };

  // Populate Whisper Dropdown (only multilingual models allowed in bilingual mode)
  const whisperModels = models.filter(m => m.model_type === 'whisper' && m.filename.endsWith('.bin') && m.language === 'multilingual' && m.is_downloaded);

  let activeWhisper = cfg?.bilingual_whisper_model || '';
  if (activeWhisper === '' || activeWhisper.endsWith('.en.bin')) {
    const firstMulti = whisperModels.find(m => m.is_downloaded);
    activeWhisper = firstMulti ? firstMulti.filename : 'ggml-tiny.bin';
  }

  if (cfg) {
    toggle.checked = cfg.bilingual_routing_enabled || false;
    if (whisperLabel) whisperLabel.textContent = activeWhisper;
    if (conformerLabel) conformerLabel.textContent = cfg.bilingual_conformer_model || 'indicconformer.int8.onnx';
  }
  updateDropdownVisibility();

  if (whisperMenu) {
    if (whisperModels.length === 0) {
      whisperMenu.innerHTML = `<div class="dropdown-item disabled" style="color: var(--text-muted); cursor: not-allowed; padding: 10px 14px;">No multilingual Whisper models downloaded</div>`;
    } else {
      whisperMenu.innerHTML = whisperModels.map(m => `
        <div class="dropdown-item ${m.filename === activeWhisper ? 'active' : ''}" data-value="${m.filename}">${m.name}</div>
      `).join('');
    }

    const items = whisperMenu.querySelectorAll('.dropdown-item:not(.disabled)');
    items.forEach(item => {
      item.addEventListener('click', async (e) => {
        e.stopPropagation();
        const selected = item.getAttribute('data-value');
        whisperLabel.textContent = selected;
        whisperDropdown.classList.remove('open');
        
        // Remove active class from siblings and add to this one
        whisperMenu.querySelectorAll('.dropdown-item').forEach(i => i.classList.remove('active'));
        item.classList.add('active');

        if (window.go?.main?.SettingsApp) {
          await window.go.main.SettingsApp.SetBilingualWhisperModel(selected);
        }
      });
    });
  }

  // Populate Conformer Dropdown
  const conformerModels = models.filter(m => m.model_type === 'whisper' && m.filename.endsWith('.onnx') && m.is_downloaded);
  if (conformerMenu) {
    if (conformerModels.length === 0) {
      conformerMenu.innerHTML = `<div class="dropdown-item disabled" style="color: var(--text-muted); cursor: not-allowed; padding: 10px 14px;">No Conformer models downloaded</div>`;
    } else {
      conformerMenu.innerHTML = conformerModels.map(m => `
        <div class="dropdown-item ${m.filename === cfg?.bilingual_conformer_model ? 'active' : ''}" data-value="${m.filename}">${m.name}</div>
      `).join('');
    }

    const items = conformerMenu.querySelectorAll('.dropdown-item:not(.disabled)');
    items.forEach(item => {
      item.addEventListener('click', async (e) => {
        e.stopPropagation();
        const selected = item.getAttribute('data-value');
        conformerLabel.textContent = selected;
        conformerDropdown.classList.remove('open');

        // Remove active class from siblings and add to this one
        conformerMenu.querySelectorAll('.dropdown-item').forEach(i => i.classList.remove('active'));
        item.classList.add('active');

        if (window.go?.main?.SettingsApp) {
          await window.go.main.SettingsApp.SetBilingualConformerModel(selected);
        }
      });
    });
  }

  // Toggle Dropdown logic
  if (whisperDropdown) {
    const trigger = whisperDropdown.querySelector('.dropdown-trigger');
    trigger?.addEventListener('click', (e) => {
      e.stopPropagation();
      whisperDropdown.classList.toggle('open');
      conformerDropdown?.classList.remove('open');
    });
  }

  if (conformerDropdown) {
    const trigger = conformerDropdown.querySelector('.dropdown-trigger');
    trigger?.addEventListener('click', (e) => {
      e.stopPropagation();
      conformerDropdown.classList.toggle('open');
      whisperDropdown?.classList.remove('open');
    });
  }

  // Close when clicking outside
  document.addEventListener('click', () => {
    whisperDropdown?.classList.remove('open');
    conformerDropdown?.classList.remove('open');
  });

  toggle.addEventListener('change', () => {
    updateDropdownVisibility();
    if (window.go?.main?.SettingsApp) {
      window.go.main.SettingsApp.SetBilingualRoutingEnabled(toggle.checked);
    }
  });
}

