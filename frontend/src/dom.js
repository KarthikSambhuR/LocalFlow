import logoImg from './assets/images/logo-universal.png';

export const root = document.getElementById('root');

// ── Settings UI DOM ────────────────────────────────────────────────────────
export const settingsOverlay = document.createElement('div');
settingsOverlay.className = 'settings-overlay';
settingsOverlay.id = 'settingsOverlay';

export const settingsModal = document.createElement('div');
settingsModal.className = 'settings-modal';

settingsModal.innerHTML = `
  <div class="window-titlebar" id="windowTitlebar">
    <div class="titlebar-brand">
      <img class="titlebar-logo" src="${logoImg}" alt="" />
      <span>LocalFlow</span>
    </div>
    <div class="titlebar-controls">
      <button class="titlebar-button" type="button" id="windowMinimizeBtn" aria-label="Minimize">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 12h14"/></svg>
      </button>
      <button class="titlebar-button" type="button" id="windowMaximizeBtn" aria-label="Maximize">
        <svg viewBox="0 0 24 24" aria-hidden="true"><rect x="6" y="6" width="12" height="12" rx="1.5"/></svg>
      </button>
      <button class="titlebar-button titlebar-close" type="button" id="windowCloseBtn" aria-label="Close">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 7l10 10M17 7 7 17"/></svg>
      </button>
    </div>
  </div>
  <div class="settings-shell">
    <div class="settings-sidebar">
      <div class="sidebar-brand">
        <img class="brand-logo" src="${logoImg}" alt="LocalFlow Logo" />
        <div>
          <div class="sidebar-header">LocalFlow</div>
          <div class="sidebar-subtitle">Your transcriber</div>
        </div>
      </div>

      <div class="sidebar-nav-shell" id="sidebarNavShell">
        <div class="sidebar-active-indicator" id="sidebarActiveIndicator"></div>

        <nav class="sidebar-nav-primary" aria-label="Primary Navigation">
          <div class="nav-item active" data-section="home">
            <svg viewBox="0 0 24 24" width="16" height="16" stroke="currentColor" fill="none" stroke-width="2"><path d="m3 9 9-7 9 7v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><polyline points="9 22 9 12 15 12 15 22"/></svg>
            Home
          </div>
          <div class="nav-item" data-section="meetings" id="navMeetings">
            <svg viewBox="0 0 24 24" width="16" height="16" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/></svg>
            Meetings
          </div>
          <div class="nav-item" data-section="insights" id="navInsights">
            <svg viewBox="0 0 24 24" width="16" height="16" stroke="currentColor" fill="none" stroke-width="2"><path d="M3 3v18h18"/><path d="M7 16V9"/><path d="M12 16V5"/><path d="M17 16v-3"/></svg>
            Insights
          </div>
          <div class="nav-item" data-section="vocabulary" id="navVocabulary">
            <svg viewBox="0 0 24 24" width="16" height="16" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 19.5v-15A2.5 2.5 0 0 1 6.5 2H20v20H6.5a2.5 2.5 0 0 1-2.5-2.5Z"/><path d="M6 6h10M6 10h10"/></svg>
            Vocabulary
          </div>
        </nav>

        <div class="sidebar-nav-bottom">
          <div class="nav-item" data-section="settings" id="navSettings">
            <svg viewBox="0 0 24 24" width="16" height="16" stroke="currentColor" fill="none" stroke-width="2"><path d="M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6Z"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1Z"/></svg>
            Settings
          </div>
        </div>
      </div>

      <div class="update-notification" id="updateNotification" style="display: none;">
        <div class="update-box">
          <div class="update-title">New Update Available</div>
          <div class="update-progress-container" id="updateProgressContainer" style="display: none;">
            <div class="update-progress-bar-bg">
              <div class="update-progress-bar-fill" id="updateProgressBar" style="width: 0%"></div>
            </div>
            <div class="update-progress-text" id="updateProgressText">Downloading... 0%</div>
          </div>
          <button id="restartUpdateBtn" class="update-btn" type="button" style="display: none;">
            <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"><path d="M21.5 2v6h-6M21.34 15.57a10 10 0 1 1-.57-8.38l5.67-5.67"/></svg>
            Restart to Update
          </button>
        </div>
      </div>

      <div class="sidebar-footer">
        <div class="shortcut-preview">
          <span>Shortcut</span>
          <div><kbd id="sideK1">Ctrl</kbd><b>+</b><kbd id="sideK2">Win</kbd></div>
        </div>
        <div class="app-version-label" id="appVersionLabel">LocalFlow v1.9.1</div>
      </div>
    </div>

    <div class="settings-content">
      <div class="content-header">
        <div class="header-breadcrumb">
          <span class="crumb-root">LocalFlow</span>
          <span class="crumb-sep">/</span>
          <span class="section-title">Home</span>
        </div>
      </div>

      <!-- ════════════════════ HOME ════════════════════ -->
      <div class="section" id="sec-home">
        <div class="home-layout">
          <div class="home-topbar">
            <div class="home-topbar-search">
              <div class="lf-search-wrap">
                <span class="lf-search-icon"><svg viewBox="0 0 24 24" width="13" height="13" stroke="currentColor" fill="none" stroke-width="2"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg></span>
                <input type="text" id="homeSearchInput" class="lf-search-input" placeholder="Search dictations..." />
                <kbd class="lf-search-kbd">Ctrl+K</kbd>
              </div>
            </div>
            <div class="home-topbar-actions">
              <button type="button" class="quiet-action-btn" id="topbarLangBtn" title="Change spoken languages">
                <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="10"/><path d="M2 12h20"/><path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"/></svg>
                <span id="topbarLangLabel">English</span>
              </button>
              <button type="button" class="quiet-action-btn" id="topbarManglishBtn" style="display: none;" title="Toggle Manglish output">
                <span id="topbarManglishLabel">Manglish</span>
              </button>
            </div>
          </div>

          <div class="home-stats-bar" id="homeRail"></div>

          <main class="home-main">
            <div class="recent-header home-toolbar">
              <div class="section-kicker" style="margin-bottom: 0;">Recent</div>
              <div class="home-toolbar-right">
                <div class="view-toggle" id="globalViewToggle" style="margin-top: 0;">
                  <div class="toggle-pill">
                    <div class="toggle-slider" id="globalToggleSlider"></div>
                    <button type="button" class="toggle-opt toggle-opt-raw" id="globalToggleRaw" data-view="raw">
                      <svg viewBox="0 0 24 24" width="10" height="10" stroke="currentColor" fill="none" stroke-width="2.5" stroke-linecap="round"><path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"/><path d="M19 10v1a7 7 0 0 1-14 0v-1"/></svg>
                      Transcription
                    </button>
                    <button type="button" class="toggle-opt toggle-opt-refined active" id="globalToggleRefined" data-view="refined">
                      <svg viewBox="0 0 24 24" width="10" height="10" stroke="currentColor" fill="none" stroke-width="2.5" stroke-linecap="round"><path d="m12 3-1.912 5.813a2 2 0 0 1-1.275 1.275L3 12l5.813 1.912a2 2 0 0 1 1.275 1.275L12 21l1.912-5.813a2 2 0 0 1 1.275-1.275L21 12l-5.813-1.912a2 2 0 0 1-1.275-1.275L12 3Z"/></svg>
                      Refined
                    </button>
                    <button type="button" class="toggle-opt toggle-opt-diff" id="globalToggleDiff" data-view="diff">
                      <svg viewBox="0 0 24 24" width="10" height="10" stroke="currentColor" fill="none" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="18" cy="18" r="3"/><circle cx="6" cy="6" r="3"/><path d="M6 9v7c0 1.1.9 2 2 2h7"/><path d="M9 6h7a2 2 0 0 1 2 2v7"/></svg>
                      Diff
                    </button>
                  </div>
                </div>
              </div>
            </div>
            <div class="history-list show-refined" id="historyList"></div>
          </main>
        </div>
      </div>

      <!-- ════════════════════ MEETINGS ════════════════════ -->
      <div class="section" id="sec-meetings">
        <div class="meeting-layout">

          <!-- 1. MAIN MEETINGS HUB VIEW -->
          <div class="meeting-subview" id="meetingHubView">
            <div class="meeting-hub-header">
              <div class="meeting-hub-title-group" style="display: flex; align-items: center; gap: 10px;">
                <span class="meetings-count-pill" id="pastMeetingsCount">0 meetings</span>
                <div class="lf-search-wrap" style="max-width: 240px;">
                  <span class="lf-search-icon"><svg viewBox="0 0 24 24" width="13" height="13" stroke="currentColor" fill="none" stroke-width="2"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg></span>
                  <input type="text" id="meetingSearchInput" class="lf-search-input" placeholder="Search meetings..." />
                </div>
              </div>

              <div class="meeting-hub-actions">
                <button type="button" id="openCompanionModalBtn" class="meeting-dropdown-btn companion-btn" title="Setup Browser Extension for Zoom, Google Meet, Teams, Webex, Discord & Slack speaker names">
                  <svg viewBox="0 0 24 24" width="13" height="13" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="10"/><circle cx="12" cy="12" r="4"/><line x1="21.17" y1="8" x2="12" y2="8"/><line x1="3.95" y1="6.06" x2="8.54" y2="14"/><line x1="10.88" y1="21.94" x2="15.46" y2="14"/></svg>
                  <span id="companionBtnText">Browser Extension</span>
                  <span class="companion-status-dot disconnected" id="companionHeaderStatusDot" title="Extension Status"></span>
                </button>

                <div class="meeting-gear-wrap" id="meetingGearWrap">
                  <button type="button" id="meetingGearBtn" class="meeting-dropdown-btn" title="Meeting transcription & summary options" aria-label="Meeting options">
                    <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.604.852.997 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z"/></svg>
                  </button>
                  <div class="meeting-gear-popover" id="meetingGearPopover">
                    <div class="meeting-gear-field">
                      <span class="meeting-gear-label">Speech Model</span>
                      <div class="custom-dropdown meeting-custom-dropdown" id="meetingModelDropdown">
                        <button type="button" class="dropdown-trigger meeting-dropdown-btn" title="Meeting STT Model">
                          <span id="meetingModelLabel">Tiny English</span>
                          <svg viewBox="0 0 24 24" width="12" height="12" stroke="currentColor" fill="none" stroke-width="2.5"><polyline points="6 9 12 15 18 9"/></svg>
                        </button>
                        <div class="dropdown-menu meeting-dropdown-menu" id="meetingModelMenu"></div>
                      </div>
                    </div>
                    <div class="meeting-gear-field">
                      <span class="meeting-gear-label">Summary Model</span>
                      <div class="custom-dropdown meeting-custom-dropdown" id="meetingLLMDropdown">
                        <button type="button" class="dropdown-trigger meeting-dropdown-btn" title="Meeting Summary Model">
                          <span id="meetingLLMLabel">Use Dictation Model</span>
                          <svg viewBox="0 0 24 24" width="12" height="12" stroke="currentColor" fill="none" stroke-width="2.5"><polyline points="6 9 12 15 18 9"/></svg>
                        </button>
                        <div class="dropdown-menu meeting-dropdown-menu" id="meetingLLMMenu"></div>
                      </div>
                    </div>
                    <div class="meeting-gear-field">
                      <span class="meeting-gear-label">Language Mode</span>
                      <button type="button" id="meetingBilingualToggle" class="meeting-dropdown-btn bilingual-btn" title="Toggle Malayalam/English bilingual routing for this meeting">
                        <span id="meetingBilingualLabel">English</span>
                        <svg viewBox="0 0 24 24" width="13" height="13" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><path d="m5 8 6 6"/><path d="m4 14 6-6 2-3"/><path d="M2 5h12"/><path d="M7 2h1"/><path d="m22 22-5-10-5 10"/><path d="M14 18h6"/></svg>
                      </button>
                    </div>
                  </div>
                </div>

                <button type="button" id="openNewMeetingModalBtn" class="meeting-new-btn">
                  <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2.5" stroke-linecap="round"><path d="M12 5v14M5 12h14"/></svg>
                  New Meeting
                </button>
              </div>
            </div>

            <div class="meetings-feed-wrapper">
              <div class="meeting-hub-empty" id="meetingHubEmptyState" style="display: none;">
                <div class="empty-sparkle-icon">
                  <svg viewBox="0 0 24 24" width="38" height="38" stroke="currentColor" fill="none" stroke-width="1.5" stroke-linecap="round"><path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"/><path d="M19 10v1a7 7 0 0 1-14 0v-1"/><line x1="12" y1="19" x2="12" y2="22"/><circle cx="12" cy="12" r="10" stroke-opacity="0.2"/></svg>
                </div>
                <div class="empty-hub-title">No Meetings Yet</div>
                <p class="empty-hub-desc">Record conversations with dual-channel mic and system audio. LocalFlow automatically separates speakers and synthesizes executive minutes in the background.</p>
                <button type="button" class="meeting-new-btn large" id="emptyNewMeetingBtn">
                  <svg viewBox="0 0 24 24" width="15" height="15" stroke="currentColor" fill="none" stroke-width="2.5" stroke-linecap="round"><path d="M12 5v14M5 12h14"/></svg>
                  Start First Meeting
                </button>
              </div>
              <div class="meeting-rows-container" id="pastMeetingsList"></div>
            </div>
          </div>

          <!-- 2. LIVE RECORDING STUDIO VIEW -->
          <div class="meeting-subview" id="meetingRecordingView" style="display: none;">
            <div class="recording-studio-header">
              <div class="recording-studio-meta">
                <div class="recording-badge-box">
                  <span class="studio-pulse-dot"></span>
                  <span class="studio-rec-tag">RECORDING</span>
                </div>
                <div class="studio-timer" id="meetingTimer">00:00:00</div>
                <div class="studio-title-display" id="studioMeetingTitleDisplay">Untitled Meeting</div>
              </div>

              <div class="meeting-levels-bar" id="meetingLevelsBar">
                <div class="level-metric" title="Microphone Level">
                  <svg viewBox="0 0 24 24" width="12" height="12" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"/><path d="M19 10v1a7 7 0 0 1-14 0v-1"/></svg>
                  <span class="level-label">Mic</span>
                  <div class="level-track"><div class="level-fill mic-fill" id="meetingMicMeter"></div></div>
                </div>
                <div class="level-metric" title="System Loopback Level">
                  <svg viewBox="0 0 24 24" width="12" height="12" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"/><path d="M19.07 4.93a10 10 0 0 1 0 14.14M15.54 8.46a5 5 0 0 1 0 7.07"/></svg>
                  <span class="level-label">System</span>
                  <div class="level-track"><div class="level-fill sys-fill" id="meetingSysMeter"></div></div>
                </div>
              </div>

              <div class="recording-studio-actions">
                <span class="feed-count-badge" id="meetingSpeakerCount">0 speakers</span>
                <span class="companion-studio-badge" id="companionStudioBadge" title="Browser Extension Status">
                  <span class="companion-status-dot disconnected" id="companionStudioDot"></span>
                  <span id="companionStudioLabel">Extension</span>
                </span>
                <button type="button" id="stopMeetingBtn" class="meeting-stop-btn danger">
                  <svg viewBox="0 0 24 24" width="13" height="13" fill="currentColor"><rect x="6" y="6" width="12" height="12" rx="2"/></svg>
                  End Meeting
                </button>
              </div>
            </div>

            <div class="studio-dialogue-pane">
              <div class="meeting-dialogue-list" id="meetingDialogueList">
                <div class="meeting-empty-state" id="meetingEmptyState">
                  <div class="empty-icon-wrap">
                    <svg viewBox="0 0 24 24" width="32" height="32" stroke="currentColor" fill="none" stroke-width="1.5" stroke-linecap="round"><path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"/><path d="M19 10v1a7 7 0 0 1-14 0v-1"/><line x1="12" y1="19" x2="12" y2="22"/></svg>
                  </div>
                  <div class="empty-title">Listening...</div>
                  <p>Speak or play audio. Transcriptions with speaker separation will appear here live.</p>
                </div>
              </div>
            </div>
          </div>

          <!-- 3. MEETING DETAIL VIEW -->
          <div class="meeting-subview" id="meetingDetailView" style="display: none;">
            <div class="detail-top-nav">
              <button type="button" class="detail-back-btn" id="meetingDetailBackBtn">
                <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2.5" stroke-linecap="round"><path d="m15 18-6-6 6-6"/></svg>
                Meetings
              </button>
              <div class="detail-heading-group">
                <div class="detail-title" id="detailMeetingTitle">Meeting Details</div>
                <div class="detail-time-range" id="detailMeetingTimeRange">Oct 13, 2026 • 10:15 AM → 10:45 AM</div>
              </div>

              <div class="detail-tabs-group">
                <button type="button" class="detail-tab active" id="detailTabMinutes">Executive Minutes</button>
                <button type="button" class="detail-tab" id="detailTabDialogue">Dialogue</button>
              </div>

              <div class="detail-action-buttons">
                <button type="button" id="copyMeetingSummaryBtn" class="meeting-ghost-btn" title="Copy text">
                  <svg viewBox="0 0 24 24" width="12" height="12" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>
                  Copy
                </button>
                <button type="button" id="regenSummaryBtn" class="meeting-ghost-btn" title="Regenerate summary">
                  <svg viewBox="0 0 24 24" width="12" height="12" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><path d="M23 4v6h-6"/><path d="M1 20v-6h6"/><path d="M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15"/></svg>
                  Regenerate
                </button>
                <button type="button" id="deleteMeetingDetailBtn" class="meeting-ghost-btn danger" title="Delete meeting">
                  <svg viewBox="0 0 24 24" width="12" height="12" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><polyline points="3 6 5 6 21 6"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/></svg>
                  Delete
                </button>
              </div>
            </div>

            <div class="detail-content-area">
              <div class="detail-pane active" id="detailPaneMinutes">
                <div class="meeting-summary-full-wrapper" id="meetingSummaryContent"></div>
              </div>
              <div class="detail-pane" id="detailPaneDialogue" style="display: none;">
                <div class="meeting-dialogue-list" id="detailDialogueList"></div>
              </div>
            </div>
          </div>

          <!-- 4. NEW MEETING MODAL DIALOG -->
          <div class="new-meeting-modal-overlay" id="newMeetingModal" style="display: none;">
            <div class="new-meeting-modal-card">
              <div class="modal-card-header">
                <div class="modal-header-icon">
                  <svg viewBox="0 0 24 24" width="20" height="20" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="10"/><circle cx="12" cy="12" r="4" fill="currentColor"/></svg>
                </div>
                <div class="modal-header-text">
                  <h3>New Meeting</h3>
                  <p>Dual-channel audio capture with instant speaker separation</p>
                </div>
                <button type="button" class="modal-close-icon" id="closeNewMeetingModalBtn">
                  <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2.5" stroke-linecap="round"><line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/></svg>
                </button>
              </div>
              <div class="modal-body">
                <label class="modal-input-label" for="meetingTitleInput">Meeting Title</label>
                <input type="text" id="meetingTitleInput" class="modal-title-input" placeholder="e.g. Sprint Planning, Client Sync, Design Review..." autocomplete="off" />
                <div class="modal-features-hint">
                  <div class="feature-hint-item">
                    <svg viewBox="0 0 24 24" width="12" height="12" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"/><path d="M19 10v1a7 7 0 0 1-14 0v-1"/></svg>
                    <span>Mic &amp; System Audio</span>
                  </div>
                  <div class="feature-hint-item">
                    <svg viewBox="0 0 24 24" width="12" height="12" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="10"/><path d="M12 6v6l4 2"/></svg>
                    <span>Background AI Summaries</span>
                  </div>
                </div>
              </div>
              <div class="modal-footer">
                <button type="button" class="modal-cancel-btn" id="cancelNewMeetingBtn">Cancel</button>
                <button type="button" class="modal-start-btn" id="startMeetingBtn">
                  <svg viewBox="0 0 24 24" width="14" height="14" fill="currentColor"><circle cx="12" cy="12" r="7"/></svg>
                  Start Recording
                </button>
              </div>
            </div>
          </div>

          <!-- 5. BROWSER EXTENSION SETUP MODAL -->
          <div class="companion-modal-overlay" id="companionModal" style="display: none;">
            <div class="companion-modal-card">
              <div class="modal-card-header">
                <div class="modal-header-icon companion-icon-badge">
                  <svg viewBox="0 0 24 24" width="20" height="20" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="10"/><circle cx="12" cy="12" r="4"/><line x1="21.17" y1="8" x2="12" y2="8"/><line x1="3.95" y1="6.06" x2="8.54" y2="14"/><line x1="10.88" y1="21.94" x2="15.46" y2="14"/></svg>
                </div>
                <div class="modal-header-text">
                  <h3>Browser Meeting Companion</h3>
                  <p>Isolates speaker audio &amp; captures names on Google Meet, Zoom, Teams, Webex, Discord &amp; Slack</p>
                </div>
                <button type="button" class="modal-close-icon" id="closeCompanionModalBtn">
                  <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2.5" stroke-linecap="round"><line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/></svg>
                </button>
              </div>

              <div class="modal-body companion-modal-body">
                <div class="companion-stepper">
                  <div class="step-pill active" id="stepPill1"><span class="step-num">1</span> Choose Browser</div>
                  <div class="step-connector"></div>
                  <div class="step-pill" id="stepPill2"><span class="step-num">2</span> Load Unpacked</div>
                  <div class="step-connector"></div>
                  <div class="step-pill" id="stepPill3"><span class="step-num">3</span> Connected</div>
                </div>

                <div class="companion-step-view active" id="companionStep1View">
                  <div class="companion-step-heading">
                    <h4>Select Your Browser</h4>
                    <p>LocalFlow automatically detects installed Chromium browsers on your computer.</p>
                  </div>
                  <div class="browser-cards-grid" id="installedBrowsersGrid"></div>
                </div>

                <div class="companion-step-view" id="companionStep2View" style="display: none;">
                  <div class="companion-step-heading">
                    <h4 id="selectedBrowserTitle">Install on Google Chrome</h4>
                    <p>Follow the 2 simple steps below. The extension folder path has been copied to your clipboard!</p>
                  </div>
                  <div class="animated-guide-container">
                    <div class="guide-card">
                      <div class="guide-card-badge">Step A</div>
                      <div class="guide-card-content">
                        <div class="guide-card-title">Open Extensions &amp; Turn ON "Developer mode"</div>
                        <p class="guide-card-desc">If your browser opened a new tab, paste the URL below into the address bar. Then toggle <strong>Developer mode</strong> in the top right.</p>
                        <div class="guide-path-box" style="margin-bottom: 10px;">
                          <span id="extensionPageUrlDisplay">chrome://extensions</span>
                          <button type="button" class="copy-path-btn" id="copyExtUrlBtn" title="Copy Extensions URL">
                            <svg viewBox="0 0 24 24" width="13" height="13" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><rect x="9" y="9" width="13" height="13" rx="2" ry="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>
                            <span id="copyExtUrlBtnText">Copy URL</span>
                          </button>
                        </div>
                        <div class="guide-visual-toggle">
                          <span>Developer mode</span>
                          <div class="mock-toggle on"><div class="mock-toggle-circle"></div></div>
                        </div>
                      </div>
                    </div>

                    <div class="guide-card">
                      <div class="guide-card-badge">Step B</div>
                      <div class="guide-card-content">
                        <div class="guide-card-title">Click "Load unpacked" &amp; Paste Path</div>
                        <p class="guide-card-desc">Click <strong>Load unpacked</strong> at the top left. In the file picker dialog, paste (Ctrl+V) the copied path into the folder bar and hit Enter.</p>
                        <div class="guide-path-box">
                          <span id="extensionFolderPathDisplay">C:\Program Files\LocalFlow\extension</span>
                          <button type="button" class="copy-path-btn" id="copyExtPathBtn" title="Copy Folder Path">
                            <svg viewBox="0 0 24 24" width="13" height="13" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><rect x="9" y="9" width="13" height="13" rx="2" ry="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>
                            <span id="copyExtPathBtnText">Copy Path</span>
                          </button>
                        </div>
                      </div>
                    </div>
                  </div>
                  <div class="launch-action-bar">
                    <button type="button" class="browser-relaunch-btn" id="relaunchBrowserBtn">
                      <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><polygon points="5 3 19 12 5 21 5 3"/></svg>
                      Re-open Browser Extensions Tab
                    </button>
                  </div>
                </div>

                <div class="companion-status-indicator-bar" id="companionConnectionBar">
                  <div class="status-pulse-circle disconnected" id="companionPulseDot"></div>
                  <div class="status-info-text">
                    <span class="status-main-label" id="companionMainStatusLabel">Waiting for connection...</span>
                    <span class="status-sub-label" id="companionSubStatusLabel">Open Google Meet, Zoom, Teams, Webex, Discord or Slack in your browser to begin streaming</span>
                  </div>
                </div>
              </div>

              <div class="modal-footer companion-modal-footer">
                <button type="button" class="modal-cancel-btn" id="companionBackBtn" style="display: none;">Back to Browsers</button>
                <button type="button" class="modal-start-btn" id="companionDoneBtn">Done</button>
              </div>
            </div>
          </div>

        </div>
      </div>

      <!-- ════════════════════ DEDICATED INSIGHTS PAGE ════════════════════ -->
      <div class="section" id="sec-insights">
        <div class="insights-wrap" id="insightsRoot"></div>
      </div>

      <!-- ════════════════════ CLEAN FOCUSED VOCABULARY PAGE ════════════════════ -->
      <div class="section" id="sec-vocabulary">
        <div class="vocab-clean-shell">
          <div class="vocab-tab-strip" id="vocabTabStrip" role="tablist">
            <button type="button" class="vocab-tab-btn active" data-vtab="keywords" role="tab" aria-selected="true">
              <svg viewBox="0 0 24 24" width="15" height="15" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><path d="M4 19.5v-15A2.5 2.5 0 0 1 6.5 2H20v20H6.5a2.5 2.5 0 0 1-2.5-2.5Z"/><path d="M8 7h8M8 11h6"/></svg>
              Keywords
            </button>
            <button type="button" class="vocab-tab-btn" data-vtab="snippets" role="tab" aria-selected="false">
              <svg viewBox="0 0 24 24" width="15" height="15" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/></svg>
              Voice Snippets
            </button>
            <button type="button" class="vocab-tab-btn" data-vtab="learned" role="tab" aria-selected="false">
              <svg viewBox="0 0 24 24" width="15" height="15" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><path d="M12 20h9"/><path d="M16.5 3.5a2.121 2.121 0 0 1 3 3L7 19l-4 1 1-4L16.5 3.5z"/></svg>
              Learned
            </button>
            <button type="button" class="vocab-tab-btn" data-vtab="style" role="tab" aria-selected="false">
              <svg viewBox="0 0 24 24" width="15" height="15" stroke="currentColor" fill="none" stroke-width="2" stroke-linecap="round"><path d="m5 8 6 6"/><path d="m4 14 6-6 2-3"/><path d="M2 5h12"/><path d="M7 2h1"/><path d="m22 22-5-10-5 10"/><path d="M14 18h6"/></svg>
              Manglish Style
            </button>
          </div>

          <!-- 1. Keywords -->
          <section class="vocab-panel active" id="vpanel-keywords">
            <div class="vocab-panel-head">
              <div>
                <h3 class="vocab-panel-title">Custom Keywords</h3>
                <p class="vocab-panel-desc">Add names, brands, and technical terms so LocalFlow spells them right every time.</p>
              </div>
              <span id="dictTokenBadge" class="vocab-token-pill">0 / 224</span>
            </div>
            <div class="vocab-budget-inline">
              <div class="vocab-meter-track">
                <div id="dictTokenProgress" class="vocab-meter-fill" style="width: 0%;"></div>
              </div>
            </div>
            <div class="vocab-composer">
              <input type="text" id="dictWordInput" class="lf-input" placeholder="Type a word, name, or phrase and press Enter..." />
              <button id="addDictWordBtn" class="lf-btn-primary">Add Keyword</button>
            </div>
            <div id="dictWordsList" class="dict-chips-grid"></div>
          </section>

          <!-- 2. Voice Snippets -->
          <section class="vocab-panel" id="vpanel-snippets">
            <div class="vocab-panel-head">
              <div>
                <h3 class="vocab-panel-title">Voice Snippets</h3>
                <p class="vocab-panel-desc">Say a short trigger phrase like &ldquo;my email&rdquo; to automatically expand it into a full address, link, or template.</p>
              </div>
            </div>
            <div style="display: flex; gap: 10px; flex-wrap: wrap;">
              <input type="text" id="snippetTriggerInput" class="lf-input" placeholder="When I say… (e.g. my email)" style="flex: 1; min-width: 170px;" />
              <input type="text" id="snippetExpansionInput" class="lf-input" placeholder="Type this instead… (e.g. name@domain.com)" style="flex: 2; min-width: 220px;" />
              <button id="addSnippetBtn" class="lf-btn-primary" style="white-space: nowrap;">Add Snippet</button>
            </div>
            <div id="voiceSnippetsList" style="display: flex; flex-direction: column; gap: 8px;"></div>
          </section>

          <!-- 3. Learned Corrections -->
          <section class="vocab-panel" id="vpanel-learned">
            <div class="vocab-panel-head">
              <div>
                <h3 class="vocab-panel-title">Learned Corrections</h3>
                <p class="vocab-panel-desc">LocalFlow quietly learns from edits you make after pasting or in history (100% local, never reads passwords).</p>
              </div>
              <div style="display: flex; align-items: center; gap: 10px;">
                <label class="toggle-switch" title="Enable Self-Learning">
                  <input type="checkbox" id="selfLearningToggle" checked />
                  <span class="toggle-track"></span>
                </label>
                <button id="clearLearnedBtn" class="kbd-btn" style="height: 30px; padding: 0 12px; font-size: 12px;">Clear All</button>
              </div>
            </div>
            <div id="learnedCorrectionsList" style="display: flex; flex-direction: column; gap: 8px;"></div>
          </section>

          <!-- 4. Manglish Style -->
          <section class="vocab-panel" id="vpanel-style">
            <div class="vocab-panel-head">
              <div>
                <h3 class="vocab-panel-title">Word Replacements</h3>
                <p class="vocab-panel-desc">Map specific Malayalam words directly to your preferred Latin spelling.</p>
              </div>
            </div>
            <div class="rule-composer">
              <input type="text" id="translitMalInput" class="lf-input" placeholder="Malayalam (e.g. ഹലോ)" />
              <span class="rule-arrow"><svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2"><line x1="5" y1="12" x2="19" y2="12"/><polyline points="12 5 19 12 12 19"/></svg></span>
              <input type="text" id="translitEngInput" class="lf-input" placeholder="Latin (e.g. Hello)" />
              <button id="addTranslitBtn" class="lf-btn-primary">Add Rule</button>
            </div>
            <div id="translitWordsList" class="mappings-list-body"></div>

            <div class="vocab-divider"></div>

            <div id="manglishPanel">
              <div class="vocab-panel-head" id="manglishPanelHeader" style="margin-bottom: 12px;">
                <div>
                  <h3 class="vocab-panel-title">Phrasing Examples</h3>
                  <p class="vocab-panel-desc">Show how you naturally spell Manglish sentences so LocalFlow matches your style.</p>
                </div>
                <button id="saveManglishExBtn" class="lf-btn-primary">Save</button>
                <svg class="models-panel-chevron" id="manglishPanelChevron" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.2" style="display: none;"><polyline points="9 18 15 12 9 6"/></svg>
              </div>
              <div class="examples-compact-grid" id="manglishPanelBody">
                <div class="example-row">
                  <span class="example-prompt"><kbd>01</kbd> ഹലോ സുഖമാണോ എന്ത് ചെയ്യുന്നു</span>
                  <input type="text" id="manglishEx1" class="lf-input" placeholder="e.g. Hello, sukhamano enth cheyyunnu?" />
                </div>
                <div class="example-row">
                  <span class="example-prompt"><kbd>02</kbd> എനിക്ക് നാളെ വരാൻ പറ്റില്ല</span>
                  <input type="text" id="manglishEx2" class="lf-input" placeholder="e.g. Enik naale varaan pattilla." />
                </div>
                <div class="example-row">
                  <span class="example-prompt"><kbd>03</kbd> നീ നാളെ കോളേജിൽ വരുന്നുണ്ടോ? നമുക്ക് ഒരുമിച്ച് പോകാം.</span>
                  <input type="text" id="manglishEx3" class="lf-input" placeholder="e.g. Nee naale collegil varunnundo? Namukku orumichu pokam." />
                </div>
                <div class="example-row">
                  <span class="example-prompt"><kbd>04</kbd> ഞാൻ ആ കാര്യം അവളോട് പറഞ്ഞു, പക്ഷെ അവൾക്ക് മനസ്സിലായില്ല.</span>
                  <input type="text" id="manglishEx4" class="lf-input" placeholder="e.g. Njan aa kaaryam avalodu paranju, pakshe avalkku manassilayilla." />
                </div>
                <div class="example-row">
                  <span class="example-prompt"><kbd>05</kbd> നീ ആ ഫയൽ എനിക്ക് വാട്സാപ്പിൽ അയച്ചു തരുമോ? ഞാൻ ഇപ്പോഴേ ഡൗൺലോഡ് ചെയ്യാം.</span>
                  <input type="text" id="manglishEx5" class="lf-input" placeholder="e.g. Nee aa file enikk WhatsAppil ayachu tharumo? Njan ippozhe download cheyyam." />
                </div>
              </div>
            </div>
          </section>
        </div>
      </div>

      <!-- ════════════════════ FLAT NATIVE SETTINGS ════════════════════ -->
      <div class="section" id="sec-settings">
        <div class="settings-flat">

          <!-- 1. Performance -->
          <div class="settings-flat-group">
            <div class="settings-flat-heading">Performance</div>
            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Mode</span>
                <span class="setting-desc" id="hwProfileSpecs">Detecting hardware…</span>
              </div>
              <div class="inline-seg" id="perfModeGrid" role="radiogroup" aria-label="Performance Mode">
                <button type="button" class="inline-seg-btn" id="perfModeFast" data-mode="fast">Fast</button>
                <button type="button" class="inline-seg-btn active" id="perfModeBalanced" data-mode="balanced">Balanced</button>
                <button type="button" class="inline-seg-btn" id="perfModeQuality" data-mode="quality">Max Quality</button>
              </div>
            </div>
          </div>

          <!-- 2. Languages & Writing -->
          <div class="settings-flat-group">
            <div class="settings-flat-heading">Languages &amp; Writing</div>
            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Languages You Speak</span>
                <span class="setting-desc" id="settingsLangSummary">English</span>
              </div>
              <button type="button" id="settingsChangeLangsBtn" class="kbd-btn" style="padding: 7px 14px; font-weight: 700;">
                Change…
              </button>
            </div>

            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Writing Polish</span>
                <span class="setting-desc">Clean up punctuation, grammar, and fillers locally</span>
              </div>
              <label class="toggle-switch">
                <input type="checkbox" id="llmEnabledToggle">
                <span class="toggle-track"></span>
              </label>
            </div>

            <div class="setting-row llm-choice-setting" id="llmToneSelection">
              <div class="setting-info">
                <span class="setting-title">Writing Tone</span>
                <span class="setting-desc">Stylistic preference for polished text</span>
              </div>
              <div class="inline-seg" id="llmToneOptions" role="group" aria-label="Refinement tone">
                <button type="button" class="inline-seg-btn llm-choice active" data-value="auto" aria-pressed="true">Auto</button>
                <button type="button" class="inline-seg-btn llm-choice" data-value="casual" aria-pressed="false">Casual</button>
                <button type="button" class="inline-seg-btn llm-choice" data-value="concise" aria-pressed="false">Concise</button>
                <button type="button" class="inline-seg-btn llm-choice" data-value="professional" aria-pressed="false">Work</button>
              </div>
            </div>
          </div>

          <!-- 3. Dictation & Microphone -->
          <div class="settings-flat-group">
            <div class="settings-flat-heading">Dictation &amp; Microphone</div>
            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Dictation Shortcut</span>
                <span class="setting-desc">Hold or press shortcut to dictate anywhere</span>
              </div>
              <button id="remapBtn" class="kbd-btn">
                <kbd id="k1Label">Ctrl</kbd> <span class="kbd-plus">+</span> <kbd id="k2Label">Win</kbd>
              </button>
            </div>

            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Dedicated Copilot Key</span>
                <span class="setting-desc">Trigger dictation directly via Windows Copilot key</span>
              </div>
              <label class="toggle-switch">
                <input type="checkbox" id="copilotKeyToggle">
                <span class="toggle-track"></span>
              </label>
            </div>

            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Microphone</span>
                <span class="setting-desc">Speech input capture device</span>
              </div>
              <div class="custom-dropdown" id="micDropdown">
                <button class="dropdown-trigger">
                  <span id="micLabel">Default</span>
                  <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2.5"><polyline points="6 9 12 15 18 9"/></svg>
                </button>
                <div class="dropdown-menu" id="micDropdownMenu" style="min-width: 200px; max-width: 320px; max-height: 250px; overflow-y: auto;">
                  <div class="dropdown-item active" data-value="Default">Default</div>
                </div>
              </div>
            </div>

            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Lower Volume While Recording</span>
                <span class="setting-desc">Automatically duck system audio during dictation</span>
              </div>
              <label class="toggle-switch">
                <input type="checkbox" id="audioDuckingToggle">
                <span class="toggle-track"></span>
              </label>
            </div>
          </div>

          <!-- 4. Appearance & System -->
          <div class="settings-flat-group">
            <div class="settings-flat-heading">Appearance &amp; System</div>
            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Accent Color</span>
                <span class="setting-desc">Highlight color across navigation and active controls</span>
              </div>
              <div class="accent-swatches" id="accentSwatches" role="radiogroup" aria-label="Accent Color">
                <button type="button" class="accent-swatch active" data-accent="blue" style="background: #3B82F6; --swatch-color: #3B82F6;" title="Electric Blue"></button>
                <button type="button" class="accent-swatch" data-accent="ember" style="background: #F97316; --swatch-color: #F97316;" title="Ember Orange"></button>
                <button type="button" class="accent-swatch" data-accent="emerald" style="background: #10B981; --swatch-color: #10B981;" title="Emerald"></button>
                <button type="button" class="accent-swatch" data-accent="violet" style="background: #8B5CF6; --swatch-color: #8B5CF6;" title="Violet"></button>
                <button type="button" class="accent-swatch" data-accent="rose" style="background: #F43F5E; --swatch-color: #F43F5E;" title="Rose"></button>
                <button type="button" class="accent-swatch" data-accent="mono" style="background: #A1A1AA; --swatch-color: #A1A1AA;" title="Monochrome"></button>
              </div>
            </div>

            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Theme</span>
                <span class="setting-desc">Interface appearance style</span>
              </div>
              <div class="custom-dropdown" id="themeDropdown">
                <button class="dropdown-trigger">
                  <span id="themeLabel">Dark Mode</span>
                  <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2.5"><polyline points="6 9 12 15 18 9"/></svg>
                </button>
                <div class="dropdown-menu">
                  <div class="dropdown-item" data-value="light">Light Mode</div>
                  <div class="dropdown-item" data-value="dark">Dark Mode</div>
                </div>
              </div>
            </div>

            <div class="setting-row-stacked">
              <div class="setting-info">
                <span class="setting-title">Floating Overlay Style</span>
                <span class="setting-desc">How the floating pill visualizes your voice</span>
              </div>
              <div class="pill-style-grid" id="pillStylePicker">
                <button type="button" class="pill-style-card" data-style="bars">
                  <div class="pill-preview pill-preview-pill">
                    <div class="pv-bars"><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i></div>
                  </div>
                  <span class="pill-style-name">Classic Bars</span>
                </button>
                <button type="button" class="pill-style-card" data-style="spectrum">
                  <div class="pill-preview pill-preview-pill">
                    <div class="pv-spectrum"><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i></div>
                  </div>
                  <span class="pill-style-name">Fine Spectrum</span>
                </button>
                <button type="button" class="pill-style-card" data-style="wave">
                  <div class="pill-preview pill-preview-pill">
                    <svg viewBox="0 0 56 20" width="56" height="20" fill="none"><path d="M 3 10 Q 10 3, 17 10 T 31 10 T 45 10 T 53 10" stroke="#ffffff" stroke-width="1.8" stroke-linecap="round"/></svg>
                  </div>
                  <span class="pill-style-name">Smooth Wave</span>
                </button>
                <button type="button" class="pill-style-card" data-style="bubble">
                  <div class="pill-preview pill-preview-bubble">
                    <canvas id="pillPreviewOrbCanvas" width="26" height="26" style="width: 26px; height: 26px; display: block;"></canvas>
                  </div>
                  <span class="pill-style-name">Thinking Orb</span>
                </button>
              </div>
            </div>

            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Live Ghost Text Preview</span>
                <span class="setting-desc">Show a live floating transcript preview while you speak</span>
              </div>
              <label class="toggle-switch">
                <input type="checkbox" id="livePreviewToggle">
                <span class="toggle-track"></span>
              </label>
            </div>

            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Launch on Startup</span>
                <span class="setting-desc">Start LocalFlow automatically when Windows boots</span>
              </div>
              <label class="toggle-switch">
                <input type="checkbox" id="startupToggle">
                <span class="toggle-track"></span>
              </label>
            </div>

            <div class="setting-row" id="startMinimizedItem">
              <div class="setting-info">
                <span class="setting-title">Start Minimized</span>
                <span class="setting-desc">Launch silently to the Windows system tray</span>
              </div>
              <label class="toggle-switch">
                <input type="checkbox" id="startMinimizedToggle">
                <span class="toggle-track"></span>
              </label>
            </div>
          </div>

          <!-- 5. Drill-Down to Dedicated Advanced Page -->
          <div class="settings-flat-group">
            <button type="button" class="settings-drill-row" id="openAdvancedSettingsBtn">
              <div class="setting-info">
                <span class="setting-title">Advanced</span>
                <span class="setting-desc">Models &amp; downloads, GPU engine, AI tuning, legacy routing, and storage</span>
              </div>
              <svg class="drill-chevron" viewBox="0 0 24 24" width="18" height="18" stroke="currentColor" fill="none" stroke-width="2.2" stroke-linecap="round"><polyline points="9 18 15 12 9 6"/></svg>
            </button>
          </div>

        </div>
      </div>

      <!-- ════════════════════ DEDICATED ADVANCED SETTINGS PAGE ════════════════════ -->
      <div class="section" id="sec-advanced">
        <div class="subpage-back-bar">
          <button type="button" class="subpage-back-btn" id="advancedBackBtn">
            <svg viewBox="0 0 24 24" width="15" height="15" stroke="currentColor" fill="none" stroke-width="2.4" stroke-linecap="round"><polyline points="15 18 9 12 15 6"/></svg>
            Settings
          </button>
        </div>

        <div class="settings-flat" style="max-width: 860px;">
          <!-- A. Speech & Refinement Models -->
          <div class="settings-flat-group">
            <div class="settings-flat-heading">Speech &amp; Refinement Models</div>
            <div style="padding: 18px 0 8px;">
              <div class="setting-group" id="groupDownloadedSTT" style="margin-bottom: 20px;">
                <label>Downloaded Speech Models</label>
                <div id="modelsDownloadedSTT"></div>
              </div>
              <div class="setting-group" id="groupDownloadedLLM" style="margin-bottom: 24px;">
                <label>Downloaded Text Refinement Models</label>
                <div id="modelsDownloadedLLM"></div>
              </div>
              <div class="setting-group" id="groupAvailableSTT" style="margin-bottom: 20px;">
                <label>Download Speech Models</label>
                <div id="modelsAvailableSTT"></div>
              </div>
              <div class="setting-group" id="groupAvailableLLM" style="margin-bottom: 8px;">
                <label>Download Text Refinement Models</label>
                <div id="modelsAvailableLLM"></div>
              </div>
            </div>
          </div>

          <!-- B. Hardware Engine & Audio -->
          <div class="settings-flat-group">
            <div class="settings-flat-heading">Hardware Engine &amp; Audio</div>
            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Processing Engine</span>
                <span class="setting-desc">Override automatic CPU / Vulkan GPU acceleration</span>
              </div>
              <div class="engine-toggle" role="group" aria-label="Processing engine">
                <button type="button" class="engine-option active" id="engineCpuBtn" data-engine="cpu">CPU</button>
                <button type="button" class="engine-option" id="engineVulkanBtn" data-engine="vulkan">Vulkan</button>
              </div>
            </div>

            <div class="setting-row" id="gpuSelectionItem" style="display: none;">
              <div class="setting-info">
                <span class="setting-title">Graphics Device</span>
                <span class="setting-desc">Target GPU accelerator for inference</span>
              </div>
              <div class="custom-dropdown" id="gpuDropdown">
                <button class="dropdown-trigger">
                  <span id="gpuLabel">Default</span>
                  <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2.5"><polyline points="6 9 12 15 18 9"/></svg>
                </button>
                <div class="dropdown-menu" id="gpuDropdownMenu" style="min-width: 200px; max-width: 320px; max-height: 250px; overflow-y: auto;">
                  <div class="dropdown-item active" data-value="Default">Default</div>
                </div>
              </div>
            </div>

            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Playback Volume</span>
                <span class="setting-desc">History audio preview volume multiplier</span>
              </div>
              <div style="display: flex; align-items: center; gap: 12px;">
                <input type="range" id="ampSlider" min="1" max="10" step="0.5" value="1" class="brutal-slider" style="width: 120px;">
                <span id="ampValue" class="badge">1.0x</span>
              </div>
            </div>

            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Mic Gain Boost</span>
                <span class="setting-desc">Pre-amplify quiet microphone recordings</span>
              </div>
              <label class="toggle-switch">
                <input type="checkbox" id="boostToggle">
                <span class="toggle-track"></span>
              </label>
            </div>
          </div>

          <!-- C. AI Refinement & Context -->
          <div class="settings-flat-group">
            <div class="settings-flat-heading">AI Refinement &amp; Context</div>
            <div class="setting-row llm-choice-setting" id="llmModeSelection">
              <div class="setting-info">
                <span class="setting-title">Refinement Strength</span>
                <span class="setting-desc">How substantially phrasing may be edited</span>
              </div>
              <div class="inline-seg" id="llmModeOptions" role="group" aria-label="Refinement strength">
                <button type="button" class="inline-seg-btn llm-choice" data-value="minimal" aria-pressed="false">Minimal</button>
                <button type="button" class="inline-seg-btn llm-choice" data-value="low" aria-pressed="false">Low</button>
                <button type="button" class="inline-seg-btn llm-choice active" data-value="medium" aria-pressed="true">Medium</button>
                <button type="button" class="inline-seg-btn llm-choice" data-value="high" aria-pressed="false">High</button>
              </div>
            </div>

            <div class="setting-row llm-choice-setting" id="llmThinkingSelection">
              <div class="setting-info">
                <span class="setting-title">Reasoning Steps</span>
                <span class="setting-desc">Enable chain-of-thought output on supported models</span>
              </div>
              <label class="toggle-switch">
                <input type="checkbox" id="llmThinkingToggle">
                <span class="toggle-track"></span>
              </label>
            </div>

            <div class="setting-row llm-choice-setting" id="llmContextSizeSelection">
              <div class="setting-info">
                <span class="setting-title">Context Window</span>
                <span class="setting-desc">Token limit for refinement memory</span>
              </div>
              <div style="display: flex; align-items: center; gap: 12px;">
                <input type="range" id="llmContextSlider" min="0" max="4" step="1" value="1" class="brutal-slider" style="width: 140px;">
                <span id="llmContextLabel" class="badge">4K</span>
              </div>
            </div>

            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Phonetic Dictionary Matching</span>
                <span class="setting-desc">Fix misheard custom words and names phonetically</span>
              </div>
              <label class="toggle-switch">
                <input type="checkbox" id="phoneticDictToggle">
                <span class="toggle-track"></span>
              </label>
            </div>

            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">App-Aware Context</span>
                <span class="setting-desc">Adapt refinement for IDEs, terminals, and browser tabs</span>
              </div>
              <label class="toggle-switch">
                <input type="checkbox" id="appContextToggle">
                <span class="toggle-track"></span>
              </label>
            </div>
          </div>

          <!-- D. Legacy Bilingual Routing -->
          <div class="settings-flat-group">
            <div class="settings-flat-heading">Legacy Bilingual Routing</div>
            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Automatic Whisper / Conformer Routing</span>
                <span class="setting-desc">Route speech between separate Whisper and IndicConformer models</span>
              </div>
              <label class="toggle-switch">
                <input type="checkbox" id="bilingualRoutingToggle">
                <span class="toggle-track"></span>
              </label>
            </div>

            <div class="setting-row bilingual-setting" id="bilingualWhisperModelSelection" style="display: none;">
              <div class="setting-info">
                <span class="setting-title">English Model</span>
                <span class="setting-desc">Active model for English speech</span>
              </div>
              <div class="custom-dropdown" id="bilingualWhisperDropdown">
                <button class="dropdown-trigger">
                  <span id="bilingualWhisperLabel">ggml-tiny.en.bin</span>
                  <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2.5"><polyline points="6 9 12 15 18 9"/></svg>
                </button>
                <div class="dropdown-menu" id="bilingualWhisperDropdownMenu" style="min-width: 200px; max-width: 320px; max-height: 250px; overflow-y: auto;"></div>
              </div>
            </div>

            <div class="setting-row bilingual-setting" id="bilingualConformerModelSelection" style="display: none;">
              <div class="setting-info">
                <span class="setting-title">Malayalam Model</span>
                <span class="setting-desc">Active model for Malayalam speech</span>
              </div>
              <div class="custom-dropdown" id="bilingualConformerDropdown">
                <button class="dropdown-trigger">
                  <span id="bilingualConformerLabel">indicconformer.int8.onnx</span>
                  <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2.5"><polyline points="6 9 12 15 18 9"/></svg>
                </button>
                <div class="dropdown-menu" id="bilingualConformerDropdownMenu" style="min-width: 200px; max-width: 320px; max-height: 250px; overflow-y: auto;"></div>
              </div>
            </div>
          </div>

          <!-- E. Storage & Retention -->
          <div class="settings-flat-group">
            <div class="settings-flat-heading">Storage &amp; Retention</div>
            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Audio Retention</span>
                <span class="setting-desc">Lifespan of recorded WAV audio files on disk</span>
              </div>
              <div class="custom-dropdown" id="audioRetentionDropdown">
                <button class="dropdown-trigger">
                  <span id="audioRetentionLabel">7 Days</span>
                  <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2.5"><polyline points="6 9 12 15 18 9"/></svg>
                </button>
                <div class="dropdown-menu">
                  <div class="dropdown-item" data-value="1">1 Day</div>
                  <div class="dropdown-item" data-value="3">3 Days</div>
                  <div class="dropdown-item" data-value="7">7 Days</div>
                  <div class="dropdown-item" data-value="14">14 Days</div>
                  <div class="dropdown-item" data-value="30">30 Days</div>
                  <div class="dropdown-item" data-value="-1">Forever</div>
                </div>
              </div>
            </div>

            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Transcription Retention</span>
                <span class="setting-desc">Lifespan of dictation text history (stats preserved)</span>
              </div>
              <div class="custom-dropdown" id="transcriptionRetentionDropdown">
                <button class="dropdown-trigger">
                  <span id="transcriptionRetentionLabel">30 Days</span>
                  <svg viewBox="0 0 24 24" width="14" height="14" stroke="currentColor" fill="none" stroke-width="2.5"><polyline points="6 9 12 15 18 9"/></svg>
                </button>
                <div class="dropdown-menu">
                  <div class="dropdown-item" data-value="7">7 Days</div>
                  <div class="dropdown-item" data-value="14">14 Days</div>
                  <div class="dropdown-item" data-value="30">30 Days</div>
                  <div class="dropdown-item" data-value="90">90 Days</div>
                  <div class="dropdown-item" data-value="180">180 Days</div>
                  <div class="dropdown-item" data-value="-1">Forever</div>
                </div>
              </div>
            </div>

            <div class="setting-row" style="align-items: flex-start;">
              <div class="setting-info" style="flex: 1;">
                <span class="setting-title">Storage Directory</span>
                <span class="setting-desc">Location of local database, cache and models</span>
                <div id="dataFolderDesc" style="font-family: monospace; font-size: 11px; background: var(--bg-sidebar); border: 1px solid var(--border); padding: 8px 12px; border-radius: 8px; color: var(--text-secondary); word-break: break-all; margin-top: 8px; max-width: 460px;">
                  Default
                </div>
              </div>
              <button id="selectFolderBtn" class="kbd-btn" style="padding: 8px 16px; font-weight: 600; margin-top: 2px;">
                Change
              </button>
            </div>

            <div class="setting-row">
              <div class="setting-info">
                <span class="setting-title">Cache Maintenance</span>
                <span class="setting-desc">Remove expired audio recordings and historical records</span>
              </div>
              <button id="purgeNowBtn" class="kbd-btn" style="padding: 8px 16px; background: rgba(239, 68, 68, 0.08); border-color: rgba(239, 68, 68, 0.25); color: #ef4444; font-weight: 600;">
                Clean Cache Now
              </button>
            </div>
          </div>
        </div>
      </div>

    </div>
  </div>
`;

settingsOverlay.appendChild(settingsModal);
root.appendChild(settingsOverlay);

// Custom confirm modal for cleanups
export const confirmModalOverlay = document.createElement('div');
confirmModalOverlay.className = 'custom-modal-overlay';
confirmModalOverlay.id = 'confirmModal';
confirmModalOverlay.innerHTML = `
  <div class="custom-modal">
    <h3>Clear All Cache?</h3>
    <p>This will permanently delete all raw audio files and transcription texts. Your historical stats will be preserved.</p>
    <div class="modal-actions">
      <button class="modal-btn cancel" id="confirmModalCancel">Cancel</button>
      <button class="modal-btn confirm" id="confirmModalConfirm">Clear Everything</button>
    </div>
  </div>
`;
root.appendChild(confirmModalOverlay);

// Onboarding overlay
export const onboardingOverlay = document.createElement('div');
onboardingOverlay.className = 'onboarding-overlay';
onboardingOverlay.id = 'onboardingOverlay';
onboardingOverlay.innerHTML = `
  <div class="onboarding-card" id="onboardingCard">
    <!-- content injected dynamically -->
  </div>
`;
root.appendChild(onboardingOverlay);
export const onboardingCard = onboardingOverlay.querySelector('#onboardingCard');
