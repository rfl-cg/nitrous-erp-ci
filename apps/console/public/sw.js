// Service worker do console: só a notificação dos alertas (CD-43). Não guarda nada em cache nem intercepta pedidos.
self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (e) => e.waitUntil(self.clients.claim()));

self.addEventListener("push", (e) => {
  let d = {};
  try {
    d = e.data.json();
  } catch {
    // carga ilegível: a notificação sai com o texto padrão (o navegador exige mostrar alguma)
  }
  e.waitUntil(
    self.registration.showNotification(d.titulo || "Alerta do Nitrous", {
      body: d.texto || "",
      icon: "/icone-192.png",
      data: { link: d.link || "/#resumo" },
    }),
  );
});

self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  let url = new URL(e.notification.data?.link || "/", self.location.origin);
  if (url.origin !== self.location.origin) url = new URL("/", self.location.origin);
  e.waitUntil(
    (async () => {
      const abertas = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
      for (const c of abertas) {
        try {
          await c.navigate(url.href);
          return c.focus();
        } catch {
          // janela fora do controle deste worker: tenta a próxima ou abre outra
        }
      }
      return self.clients.openWindow(url.href);
    })(),
  );
});
