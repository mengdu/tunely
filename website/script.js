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
const installerTypes = [
  { key: 'darwin-arm64', pattern: /^tunely-.+-arm64\.dmg$/, platform: 'macOS', architecture: 'arm64', detail: 'Apple Silicon · .dmg' },
  { key: 'darwin-amd64', pattern: /^tunely-.+-amd64\.dmg$/, platform: 'macOS', architecture: 'amd64', detail: 'Intel · .dmg' },
  { key: 'windows-amd64', pattern: /^tunely-setup-.+-amd64\.exe$/, platform: 'Windows', architecture: 'amd64', detail: 'x64 · installer' },
  { key: 'windows-arm64', pattern: /^tunely-setup-.+-arm64\.exe$/, platform: 'Windows', architecture: 'arm64', detail: 'ARM64 · installer' },
  { key: 'linux-amd64', pattern: /^tunely_.+_amd64\.deb$/, platform: 'Linux', architecture: 'amd64', detail: 'x64 · .deb' },
  { key: 'linux-arm64', pattern: /^tunely_.+_arm64\.deb$/, platform: 'Linux', architecture: 'arm64', detail: 'ARM64 · .deb' },
  { key: 'linux-amd64-rpm', pattern: /^tunely-.+\.x86_64\.rpm$/, platform: 'Linux', architecture: 'amd64', detail: 'x64 · .rpm' },
  { key: 'linux-arm64-rpm', pattern: /^tunely-.+\.aarch64\.rpm$/, platform: 'Linux', architecture: 'arm64', detail: 'ARM64 · .rpm' },
  { key: 'linux-amd64-archive', pattern: /^tunely-.+-linux-amd64\.tar\.gz$/, platform: 'Linux', architecture: 'amd64', detail: 'x64 · .tar.gz' },
  { key: 'linux-arm64-archive', pattern: /^tunely-.+-linux-arm64\.tar\.gz$/, platform: 'Linux', architecture: 'arm64', detail: 'ARM64 · .tar.gz' },
];
const pickers = [...document.querySelectorAll('.download-picker')];

// "MacIntel" is also reported on Apple Silicon. Only explicit ARM signals
// or browser client hints can select a Mac architecture reliably.
function inferDevice(browser, hints = {}) {
  const ua = browser.userAgent || '';
  const platform = hints.platform || browser.userAgentData?.platform || browser.platform || '';
  if (browser.userAgentData?.mobile || /Android|iPhone|iPad|iPod|CrOS/i.test(ua)
    || (/Mac/i.test(platform) && browser.maxTouchPoints > 1)) {
    return { platform: null, architecture: null };
  }
  let os = null;
  if (/mac/i.test(platform)) os = 'macOS';
  else if (/win/i.test(platform)) os = 'Windows';
  else if (/linux/i.test(platform)) os = 'Linux';
  else if (!platform) {
    if (/Macintosh/i.test(ua)) os = 'macOS';
    else if (/Windows/i.test(ua)) os = 'Windows';
    else if (/Linux/i.test(ua)) os = 'Linux';
  }
  let architecture = null;
  if (hints.bitness === '64') {
    if (/^arm/i.test(hints.architecture || '')) architecture = 'arm64';
    else if (/^x86/i.test(hints.architecture || '')) architecture = 'amd64';
  }
  if (!architecture && /arm64|aarch64/i.test(platform + ' ' + ua)) architecture = 'arm64';
  if (!architecture && os === 'Linux' && /x86_64|amd64/i.test(platform + ' ' + ua)) architecture = 'amd64';
  return { platform: os, architecture };
}

async function detectDevice(browser) {
  const fallback = inferDevice(browser);
  if (!fallback.platform || !browser.userAgentData?.getHighEntropyValues) return fallback;
  let timer;
  try {
    const hints = await Promise.race([
      browser.userAgentData.getHighEntropyValues(['architecture', 'bitness', 'platform']),
      new Promise((resolve) => { timer = setTimeout(() => resolve({}), 1500); }),
    ]);
    return inferDevice(browser, hints);
  } catch {
    return fallback;
  } finally {
    clearTimeout(timer);
  }
}

function selectInstallers(installers, device) {
  if (!device.platform) return installers;
  const sameOS = installers.filter((item) => item.platform === device.platform);
  if (!device.architecture) return sameOS;
  const matching = sameOS.filter((item) => item.architecture === device.architecture);
  return matching.length ? matching : sameOS;
}

const deviceReady = detectDevice(navigator).then((device) => {
  document.querySelectorAll('[data-download-label]').forEach((label) => {
    label.textContent = device.platform ? `Download for ${device.platform}` : 'Download Tunely';
  });
  return device;
});

function renderRecommendations(installers, release, device) {
  const selected = selectInstallers(installers, device);
  let status = `Latest release · ${release.tag_name}`;
  if (device.platform) status += ` · ${device.platform}`;
  if (!selected.length) status += ' · See all downloads for other platforms.';
  else if (device.architecture && !selected.some((item) => item.architecture === device.architecture)) {
    status += ' · Other architectures available below.';
  }
  pickers.forEach((picker) => {
    picker.querySelector('.release-status').textContent = status;
    const links = selected.map((installer) => {
      const link = document.createElement('a');
      link.className = 'installer-link';
      link.href = installer.url;
      link.setAttribute('aria-label', `Download Tunely for ${installer.platform}, ${installer.detail}`);
      const heading = document.createElement('span');
      const title = document.createElement('strong');
      title.textContent = installer.platform;
      const detail = document.createElement('small');
      detail.textContent = installer.detail;
      heading.append(title, detail);
      const size = document.createElement('span');
      size.className = 'installer-size';
      size.textContent = Number.isFinite(installer.size) && installer.size > 0
        ? `${new Intl.NumberFormat('en-US', { maximumFractionDigits: 1 }).format(installer.size / 1000000)} MB ↓` : '↓';
      link.append(heading, size);
      return link;
    });
    picker.querySelector('.release-assets').replaceChildren(...links);
  });
}

let releaseRequest;
function loadDownloads() {
  if (releaseRequest) return releaseRequest;
  pickers.forEach((picker) => {
    picker.querySelector('.release-status').textContent = 'Finding the latest release…';
  });
  releaseRequest = (async () => {
    try {
      const response = await fetch('https://api.github.com/repos/mengdu/tunely/releases/latest', {
        headers: { Accept: 'application/vnd.github+json' },
        signal: AbortSignal.timeout(6000),
      });
      if (!response.ok) throw new Error('Release unavailable');
      const release = await response.json();
      if (!Array.isArray(release.assets) || release.draft || release.prerelease) throw new Error('No published release');
      const installers = installerTypes.flatMap((info) => {
        const asset = release.assets.find((item) => item && typeof item.name === 'string'
          && info.pattern.test(item.name)
          && typeof item.browser_download_url === 'string'
          && item.browser_download_url.startsWith('https://github.com/mengdu/tunely/releases/download/'));
        return asset ? [{ ...info, url: asset.browser_download_url, size: asset.size }] : [];
      });
      if (!installers.length || typeof release.tag_name !== 'string') throw new Error('No installers');
      document.querySelectorAll('[data-download]').forEach((link) => {
        const installer = installers.find((item) => item.key === link.dataset.download);
        if (installer) link.href = installer.url;
      });
      document.getElementById('release-status').textContent = `${release.tag_name} · macOS, Windows & Linux · Free & open source`;
      renderRecommendations(installers, release, await deviceReady);
    } catch {
      pickers.forEach((picker) => {
        picker.querySelector('.release-status').textContent = 'Get the latest installers on GitHub below.';
      });
      releaseRequest = null; // Opening a picker retries a failed request.
    }
  })();
  return releaseRequest;
}

pickers.forEach((picker) => {
  picker.addEventListener('toggle', () => {
    if (!picker.open) return;
    pickers.forEach((other) => { if (other !== picker) other.open = false; });
    loadDownloads();
  });
  picker.querySelector('.all-platforms-link').addEventListener('click', () => {
    document.getElementById('all-downloads').open = true;
    picker.open = false;
  });
});
document.addEventListener('click', (event) => {
  pickers.forEach((picker) => { if (!picker.contains(event.target)) picker.open = false; });
});
document.addEventListener('keydown', (event) => {
  if (event.key !== 'Escape') return;
  pickers.forEach((picker) => {
    if (picker.open) {
      picker.open = false;
      picker.querySelector('summary').focus();
    }
  });
});

loadDownloads();
