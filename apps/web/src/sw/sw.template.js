// Service worker do Modo vendedor (LX-00a). Escopo: só /campo (registrado assim em lib/pwa.ts); o ERP no computador nunca passa por aqui.
// O vite.config.ts troca __PRECACHE__ pela lista de arquivos do app (index.html, JS/CSS/fontes de /campo) e __VERSAO__ por um hash dela.
//
// Regras de cache (decisão do LX-00a):
//  - casca (index.html + arquivos com hash): pré-cache na instalação; navegação tenta a rede e cai no index.html guardado;
//  - miniaturas /v1/campo/foto/*: cache-first, no máximo MAX_FOTOS (as mais antigas saem primeiro);
//  - leitor de código em WebAssembly (/assets/*.wasm, ~1 MB, só quem não tem BarcodeDetector nativo): guardado na primeira vez que alguém usa o leitor;
//  - «Compartilhar» do celular (share_target do manifesto, LX-09): o POST em /campo/compartilhar guarda os arquivos (ou o texto) no cache
//    nitrous-compartilhado e abre /campo/precos, que os pega uma vez só;
//  - Web Push (LX-12): «push» mostra a notificação (título, texto, ícone) e «notificationclick» abre ou foca o app na rota do aviso.
//    O escopo /campo não importa para o push; o link só vale dentro do próprio endereço do app;
//  - NADA mais: JSON autenticado da API e /v1/auth/* nunca passam por aqui (os dados offline ficam no IndexedDB, gerido pelo app).
const VERSAO = "__VERSAO__";
const CASCA = `nitrous-casca-${VERSAO}`;
const FOTOS = "nitrous-fotos-v1";
const MAX_FOTOS = 400;
const ARQUIVOS = __PRECACHE__;
const ESPERA_REDE_MS = 4000;

self.addEventListener("install", (e) => {
  // sem skipWaiting: a versão nova espera o app avisar «nova versão» e o vendedor tocar em atualizar
  e.waitUntil(caches.open(CASCA).then((c) => c.addAll(ARQUIVOS)));
});

self.addEventListener("activate", (e) => {
  e.waitUntil(
    (async () => {
      for (const nome of await caches.keys()) if (nome.startsWith("nitrous-casca-") && nome !== CASCA) await caches.delete(nome);
      await self.clients.claim();
    })(),
  );
});

self.addEventListener("message", (e) => {
  if (e.data === "pular-espera") self.skipWaiting();
});

const comTempo = (p, ms) => new Promise((ok, erro) => { const t = setTimeout(() => erro(new Error("tempo")), ms); p.then((r) => (clearTimeout(t), ok(r)), (x) => (clearTimeout(t), erro(x))); });

async function navegacao(req) {
  try {
    return await comTempo(fetch(req), ESPERA_REDE_MS);
  } catch {
    const c = await caches.open(CASCA);
    return (await c.match("/index.html")) ?? Response.error();
  }
}

async function foto(req) {
  const c = await caches.open(FOTOS);
  const guardada = await c.match(req.url);
  if (guardada) return guardada;
  const res = await fetch(req);
  if (res.ok) {
    await c.put(req.url, res.clone());
    const chaves = await c.keys();
    for (const k of chaves.slice(0, Math.max(0, chaves.length - MAX_FOTOS))) await c.delete(k);
  }
  return res;
}

async function sobDemanda(req) {
  const c = await caches.open(CASCA);
  const guardado = await c.match(req.url);
  if (guardado) return guardado;
  const res = await fetch(req);
  if (res.ok) await c.put(req.url, res.clone());
  return res;
}

const COMPARTILHADO = "nitrous-compartilhado";
const MAX_COMPARTILHADOS = 8;
const MAX_ARQUIVO = 8 * 1024 * 1024;

async function compartilhado(req) {
  try {
    const f = await req.formData();
    const c = await caches.open(COMPARTILHADO);
    for (const k of await c.keys()) await c.delete(k);
    let n = 0;
    let total = 0;
    for (const a of f.getAll("arquivos")) {
      if (typeof a === "string") continue;
      // mesmos limites do envio: 8 páginas de até 8 MB; o que passar disso é ignorado
      if (n >= MAX_COMPARTILHADOS || a.size > MAX_ARQUIVO || total + a.size > MAX_ARQUIVO * MAX_COMPARTILHADOS) continue;
      total += a.size;
      await c.put(`/compartilhado/${n++}/${encodeURIComponent(a.name || "encarte")}`, new Response(a, { headers: { "Content-Type": a.type || "application/octet-stream" } }));
    }
    const texto = ["title", "text", "url"].map((k) => f.get(k)).filter((v) => typeof v === "string" && v).join("\n");
    if (!n && texto) await c.put("/compartilhado/texto", new Response(texto));
  } catch {
    /* sem o que compartilhar: abre a tela do mesmo jeito */
  }
  return Response.redirect("/campo/precos?compartilhado=1", 303);
}

self.addEventListener("fetch", (e) => {
  const req = e.request;
  if (req.method === "POST" && new URL(req.url).pathname === "/campo/compartilhar") return void e.respondWith(compartilhado(req));
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;
  if (req.mode === "navigate") {
    if (url.pathname === "/campo" || url.pathname.startsWith("/campo/")) e.respondWith(navegacao(req));
    return;
  }
  if (url.pathname.startsWith("/v1/campo/foto/")) return void e.respondWith(foto(req));
  if (url.pathname.startsWith("/assets/") && url.pathname.endsWith(".wasm")) return void e.respondWith(sobDemanda(req));
  if (ARQUIVOS.includes(url.pathname)) e.respondWith(caches.open(CASCA).then((c) => c.match(url.pathname)).then((r) => r ?? fetch(req)));
});

// ---- Web Push (LX-12) ----
self.addEventListener("push", (e) => {
  let d = {};
  try {
    d = e.data ? e.data.json() : {};
  } catch {
    d = { texto: e.data ? e.data.text() : "" };
  }
  e.waitUntil(
    self.registration.showNotification(d.titulo || "Nitrous ERP", {
      body: d.texto || "",
      tag: d.tag || undefined,
      icon: "/icone-192.png",
      badge: "/icone-192.png",
      data: { link: typeof d.link === "string" ? d.link : "/" },
    }),
  );
});

self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  e.waitUntil(
    (async () => {
      let alvo = new URL("/", self.location.origin);
      try {
        const u = new URL(e.notification.data?.link || "/", self.location.origin);
        if (u.origin === self.location.origin) alvo = u; // link de outro endereço nunca abre
      } catch {
        /* link inválido: abre o início */
      }
      for (const c of await self.clients.matchAll({ type: "window", includeUncontrolled: true })) {
        if (new URL(c.url).origin !== self.location.origin) continue;
        await c.focus().catch(() => undefined);
        if ("navigate" in c) await c.navigate(alvo.href).catch(() => undefined);
        return;
      }
      await self.clients.openWindow(alvo.href);
    })(),
  );
});
