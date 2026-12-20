// I-19: robustez a `net::ERR_NETWORK_CHANGED`.
// O Chromium/Edge trata qualquer mudança de interface de rede do host (outro agente criando ou apagando rede ou contêiner
// Docker) como «rede mudou» e aborta as requisições em andamento, até as de 127.0.0.1. Numa página servida pelo Vite de
// desenvolvimento (centenas de módulos), isso deixa a tela em branco. Nenhuma flag do navegador desliga isso (testado:
// NetworkChangeNotifier, NetworkServiceInProcess, --no-proxy-server, --disable-ipv6… sem efeito).
//
// Aqui, só para esse erro: se um recurso estático da PÁGINA (documento, script, folha de estilo) falhar com
// ERR_NETWORK_CHANGED logo depois de um `goto`/`reload`, a página é recarregada (até 6 vezes). Não há retry de teste, não
// mexe em asserção e não faz nada quando o erro é outro.
// Script que falha DEPOIS de um clique ou tecla naquele documento não recarrega: a tela já está de pé e a recarga apagaria o
// que o teste preencheu (assistente de cadastro, código do e-mail, janela aberta). Chunk que faltar daí em diante é o próprio
// app que recupera (BND-01, router.tsx).
// Ativação: importado por playwright.config.ts (que roda também em cada worker); embrulha `chromium.launch` → `newContext`
// → `newPage` → `goto`/`reload` com a API pública. Desligue com E2E_SEM_RETRY_REDE=1.
import { chromium, type Browser, type BrowserContext, type Page } from "@playwright/test";

const ERRO = "net::ERR_NETWORK_CHANGED";
// Lote 40 (I): `page.goto` aborta com ERR_ABORTED quando a própria página começa outra navegação (recarga do BND-01, do service
// worker ou da sessão) enquanto o documento carrega. A navegação pedida não chegou a terminar: repetir o `goto` é inofensivo.
const ERRO_ABORTADO = "net::ERR_ABORTED";
const MAX_ABORTADAS = 3;
const JANELA_MS = 30_000; // só falhas até 30 s depois da navegação contam (app subindo e chunks das rotas lazy logo após o login)
const MAX_RECARGAS = 6;
const ESTATICOS = new Set(["document", "script", "stylesheet"]);

// Marca o documento que já recebeu um clique, toque ou tecla. Não serve `navigator.userActivation`: o `evaluate` do Playwright já o liga.
function marcarInteracao() {
  const marcar = () => ((window as Window & { __e2eInteragiu?: boolean }).__e2eInteragiu = true);
  addEventListener("pointerdown", marcar, true);
  addEventListener("keydown", marcar, true);
}

function vigiar(page: Page) {
  const marcada = page as Page & { __redeRetry?: boolean };
  if (marcada.__redeRetry) return;
  marcada.__redeRetry = true;
  const goto = page.goto.bind(page);
  const reload = page.reload.bind(page);
  void page.addInitScript(marcarInteracao).catch(() => undefined); // entra na fila antes do primeiro goto
  let navegouEm = 0;
  let recargas = 0;
  let recarregando: Promise<unknown> | null = null;

  page.on("requestfailed", (req) => {
    if (page.isClosed() || req.failure()?.errorText !== ERRO) return;
    if (req.method() !== "GET" || !ESTATICOS.has(req.resourceType())) return;
    if (Date.now() - navegouEm > JANELA_MS || recargas >= MAX_RECARGAS || recarregando) return;
    const script = req.resourceType() === "script";
    recarregando = (async () => {
      // sem resposta (a página está navegando) conta como sem interação: recarrega, como antes
      if (script && (await page.evaluate(() => !!(window as Window & { __e2eInteragiu?: boolean }).__e2eInteragiu).catch(() => false))) return;
      recargas++;
      await reload({ waitUntil: "load" }).catch(() => undefined);
      navegouEm = Date.now();
    })().finally(() => {
      recarregando = null;
    });
  });

  // No toque, fechar a última folha dispara history.back() assíncrono; um goto/reload no meio dele aborta (net::ERR_ABORTED).
  // Antes de navegar, espera a entrada da folha sair do histórico (até 3 s; página nova ou fechada não espera).
  const esperarFolhas = async () => {
    const fim = Date.now() + 3_000;
    while (!page.isClosed() && Date.now() < fim) {
      const aberta = await page.evaluate(() => !!history.state?.nitrousLayer).catch(() => false);
      if (!aberta) return;
      await page.waitForTimeout(100).catch(() => undefined);
    }
  };

  page.goto = (async (url: string, opts?: Parameters<Page["goto"]>[1]) => {
    await esperarFolhas();
    navegouEm = Date.now();
    recargas = 0;
    let abortadas = 0;
    for (let i = 0; ; i++) {
      try {
        return await goto(url, opts);
      } catch (e) {
        // o próprio goto pode falhar com o erro (documento principal): tenta de novo
        if (String(e).includes(ERRO_ABORTADO) && !page.isClosed() && abortadas++ < MAX_ABORTADAS) {
          navegouEm = Date.now();
          continue;
        }
        if (i >= MAX_RECARGAS || !String(e).includes(ERRO)) throw e;
        navegouEm = Date.now();
      }
    }
  }) as Page["goto"];
  page.reload = (async (opts?: Parameters<Page["reload"]>[0]) => {
    await esperarFolhas();
    navegouEm = Date.now();
    return reload(opts);
  }) as Page["reload"];
}

function vigiarContexto(ctx: BrowserContext) {
  ctx.pages().forEach(vigiar);
  ctx.on("page", vigiar);
  const newPage = ctx.newPage.bind(ctx);
  ctx.newPage = async () => {
    const p = await newPage();
    vigiar(p);
    return p;
  };
}

function vigiarBrowser(b: Browser) {
  const newContext = b.newContext.bind(b);
  b.newContext = (async (...a: Parameters<Browser["newContext"]>) => {
    const c = await newContext(...a);
    vigiarContexto(c);
    return c;
  }) as Browser["newContext"];
  const newPage = b.newPage.bind(b);
  b.newPage = (async (...a: Parameters<Browser["newPage"]>) => {
    const p = await newPage(...a);
    vigiar(p);
    return p;
  }) as Browser["newPage"];
}

const marca = Symbol.for("nitrous.e2e.rede-retry");
const alvo = chromium as typeof chromium & { [marca]?: boolean };
if (!process.env.E2E_SEM_RETRY_REDE && !alvo[marca]) {
  alvo[marca] = true;
  const launch = alvo.launch.bind(alvo);
  alvo.launch = (async (...a: Parameters<typeof chromium.launch>) => {
    const b = await launch(...a);
    vigiarBrowser(b);
    return b;
  }) as typeof chromium.launch;
}
