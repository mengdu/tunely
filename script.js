'use strict';

const themeToggle = document.getElementById('theme-toggle');
const themeMeta = document.querySelector('meta[name="theme-color"]');

function applyTheme(theme) {
  document.documentElement.dataset.theme = theme;
  const label = `Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`;
  themeToggle.setAttribute('aria-label', label);
  themeToggle.setAttribute('title', label);
  themeMeta.setAttribute('content', theme === 'dark' ? '#0c111c' : '#f8faff');
}

applyTheme(document.documentElement.dataset.theme);
themeToggle.addEventListener('click', () => {
  const next = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark';
  applyTheme(next);
  try { localStorage.setItem('tunely-theme', next); } catch {}
});

// The GitHub release page remains the download destination if the API is
// unavailable, rate limited, or there is no published release yet.
async function loadDownloads() {
  try {
    const response = await fetch('https://api.github.com/repos/mengdu/tunely/releases/latest', {
      headers: { Accept: 'application/vnd.github+json' },
      signal: AbortSignal.timeout(6000),
    });
    if (!response.ok) return;
    const release = await response.json();
    if (!Array.isArray(release.assets) || release.draft || release.prerelease) return;
    let found = 0;
    document.querySelectorAll('[data-architecture]').forEach((link) => {
      const suffix = `-${link.dataset.architecture}.dmg`;
      const asset = release.assets.find((item) => typeof item.name === 'string'
        && item.name.startsWith('tunely-') && item.name.endsWith(suffix)
        && typeof item.browser_download_url === 'string'
        && item.browser_download_url.startsWith('https://github.com/mengdu/tunely/releases/download/'));
      if (asset) {
        link.href = asset.browser_download_url;
        found++;
      }
    });
    if (found === 2 && typeof release.tag_name === 'string') {
      document.getElementById('release-status').textContent = `${release.tag_name} · macOS · Open the DMG and drag Tunely to Applications.`;
    }
  } catch {
    // Links work without JavaScript or a successful API response.
  }
}

loadDownloads();
