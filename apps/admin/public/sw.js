// Dashuri Admin service worker: makes the app installable (Android, Mac).
// It caches nothing: every page and API call goes to the network, so the
// app always shows live data and never keeps review media on the device.
self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (e) => e.waitUntil(self.clients.claim()));
self.addEventListener('fetch', () => {});
