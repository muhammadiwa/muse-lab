// Minimal Web Push service worker (M6 foundation). Push delivery requires
// VAPID keys on the server; this handler only displays what arrives.
self.addEventListener("push", (event) => {
  let data = {};
  try { data = event.data ? event.data.json() : {}; } catch (e) { data = {}; }
  const title = data.title || "Muse Lab";
  event.waitUntil(
    self.registration.showNotification(title, {
      body: data.body || "",
      data: { link: data.link || "/notifications" },
    })
  );
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const link = (event.notification.data && event.notification.data.link) || "/notifications";
  event.waitUntil(clients.openWindow(link));
});
