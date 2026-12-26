import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { vigiarErrosDaPagina } from "./helpers/erros-pagina";
import { TEMPO } from "./helpers/tempos";

// CO-05: Modo ligação. O reconhecimento e a voz do navegador são FALSOS (addInitScript): o teste fala por `window.__falar` e lê o que o
// assistente «falaria» em `window.__falas`. A API usa a IA falsa; nada fala com um provedor de verdade. Roda no desktop e nos perfis de toque.
const alvosDaLigacao = { navegacao: ".lig .cb, .lig .route, .lig .c-mic, .lig .c-cards .icon-btn", conteudo: ".lig .c-status, .lig .c-cap" };

async function falsificarVoz(context: BrowserContext, { reconhece = true }: { reconhece?: boolean } = {}) {
  await context.addInitScript((reconhece) => {
    const w = window as unknown as Record<string, unknown>;
    w.__falas = [] as string[];
    w.__prender = false;
    w.__sr = null;
    if (reconhece) {
      class Falso {
        lang = ""; interimResults = false; continuous = false; maxAlternatives = 1;
        onresult: ((e: unknown) => void) | null = null; onerror: ((e: unknown) => void) | null = null; onend: (() => void) | null = null; onspeechstart: (() => void) | null = null;
        start() { w.__sr = this; }
        stop() { w.__sr = null; setTimeout(() => this.onend?.(), 5); }
        abort() { w.__sr = null; }
      }
      Object.assign(window, { webkitSpeechRecognition: Falso, SpeechRecognition: Falso });
    } else {
      // sem reconhecimento no aparelho E sem gravação: senão a transcrição do servidor (CO-05) assume e a ligação segue
      Object.assign(window, { webkitSpeechRecognition: undefined, SpeechRecognition: undefined, MediaRecorder: undefined });
    }
    // fala por `__falar(texto, final)`: parcial não encerra; final encerra o reconhecimento (como `continuous = false`) e ele reabre sozinho
    w.__falar = (texto: string, final: boolean) => {
      const sr = w.__sr as { onresult?: (e: unknown) => void; onend?: () => void } | null;
      if (!sr) return false;
      const r = Object.assign([{ transcript: texto }], { isFinal: final });
      sr.onresult?.({ resultIndex: 0, results: [r] });
      if (final) { w.__sr = null; setTimeout(() => sr.onend?.(), 5); }
      return true;
    };
    // voz do aparelho falsa: cada frase vai para `__falas`; termina sozinha em 250 ms, a não ser que o teste a segure (`__prender`)
    let atual: { text: string; onend?: () => void } | null = null;
    Object.assign(window, {
      SpeechSynthesisUtterance: class { text: string; lang = ""; voice = null; onend: (() => void) | null = null; onerror: (() => void) | null = null; constructor(t: string) { this.text = t; } },
    });
    // `window.speechSynthesis` só tem leitura: Object.assign lançava TypeError e a voz real seguia no lugar da falsa (nenhuma fala chegava em `__falas`)
    Object.defineProperty(window, "speechSynthesis", {
      configurable: true,
      value: {
        getVoices: () => [],
        speak: (u: { text: string; onend?: () => void }) => { atual = u; (w.__falas as string[]).push(u.text); if (!w.__prender) setTimeout(() => { if (atual === u) { atual = null; u.onend?.(); } }, 250); },
        cancel: () => { atual = null; },
        addEventListener: () => undefined, removeEventListener: () => undefined,
      },
    });
  }, reconhece);
}

const falar = async (page: Page, texto: string, final = true) => {
  await page.waitForFunction(() => !!(window as unknown as { __sr: unknown }).__sr);
  await page.evaluate(([t, f]) => (window as unknown as { __falar: (t: string, f: boolean) => boolean }).__falar(t as string, f as boolean), [texto, final]);
};
const falas = (page: Page) => page.evaluate(() => (window as unknown as { __falas: string[] }).__falas);

async function preparar(page: Page, sufixo: string) {
  const email = `co05.${sufixo}@nitrous.test`;
  await cadastrarEmpresa(page, "Empresa CO05", email, { nome: "Admin CO05" });
  const { get, post } = await apiLogada(page.request, email);
  const lojas = await get("/lojas");
  const loja = lojas[0].id as string;
  await post("/clientes", { tipo_pessoa: "PF", nome: "Maria Souza", email: `maria.${sufixo}@nitrous.test` });
  for (const nome of ["Parafuso Sextavado", "Parafuso Philips", "Cabo USB"]) await post("/produtos", { nome, custo: "10,00", lojas: [{ loja_id: loja, atual: "20" }] });
  const vivo = async () => (await get("/ia/pedido-vivo")).pedido;
  return { vivo };
}

async function abrirLigacao(page: Page) {
  await page.getByTestId("assistente-ia").click();
  await expect(page.getByTestId("painel-ia")).toBeVisible();
  await page.getByTestId("ia-ligar").click();
  await expect(page.getByTestId("ligacao-voz")).toBeVisible();
}

test("ligação: ouve sem segurar o microfone, fala frase a frase, deixa interromper e só grava com «confirmo»", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.varredura);
  const projeto = testInfo.project;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  await falsificarVoz(context);
  const page = await context.newPage();
  const { erros } = vigiarErrosDaPagina(page);
  const api = await preparar(page, `${projeto.name}.${Date.now()}`);

  await abrirLigacao(page);
  // «Conheça a voz»: opções da prévia e a promessa de que o áudio não é guardado
  const voz = page.getByTestId("ligacao-voz");
  await expect(voz.getByRole("radio")).toHaveCount(3);
  await expect(voz).toContainText("O áudio não é guardado");
  await voz.getByRole("switch", { name: "Mostrar legendas" }).click();
  await voz.getByRole("switch", { name: "Mostrar legendas" }).click();
  await page.getByTestId("ligacao-iniciar").click();

  const lig = page.getByTestId("ligacao");
  await expect(lig).toBeVisible();
  await expect(page.getByTestId("ligacao-mic")).toContainText("Microfone aberto"); // indicador sempre visível
  await expect(page.getByTestId("ligacao-status")).toHaveText("Ouvindo…");

  // fala 1: sem tocar no microfone; o texto segue pelo mesmo caminho do chat (comando local, sem IA)
  await falar(page, "cliente maria", false);
  await expect(page.getByTestId("ligacao-status")).toHaveText("Ouvindo você…");
  await falar(page, "cliente maria souza");
  await expect.poll(async () => (await falas(page)).length).toBeGreaterThan(0);
  await expect(page.getByTestId("ligacao-legenda")).toContainText(/Maria Souza/i);

  // falar por cima: a voz fica presa, a pessoa interrompe e a frase falada segue
  await page.evaluate(() => { (window as unknown as { __prender: boolean }).__prender = true; });
  const antes = (await falas(page)).length;
  await falar(page, "duas caixas de parafuso");
  await expect.poll(async () => (await falas(page)).length).toBeGreaterThan(antes);
  await expect(page.getByTestId("ligacao-status")).toHaveText("Falando…");
  await falar(page, "espera um pouco", false);
  await expect(page.getByTestId("ligacao-status")).toHaveText("Ouvindo você…");
  await expect(lig.locator(".bi.on")).toBeVisible();
  await falar(page, "espera um pouco");
  await page.evaluate(() => { (window as unknown as { __prender: boolean }).__prender = false; });
  await expect(page.getByTestId("ligacao-status")).toHaveText(/Ouvindo…|Falando…|Pensando…/);

  // cartões na ligação: o badge avisa; escolher por toque no cartão
  await page.getByTestId("ligacao-cartoes-botao").click();
  const escolha = page.getByTestId("ligacao-cartoes").getByTestId("cartao-escolha").last();
  await expect(escolha).toBeVisible();
  await escolha.getByRole("button", { name: /Parafuso Philips/ }).click();
  await expect(page.getByTestId("ligacao-cartoes").getByTestId("cartao-carrinho").last()).toContainText("Parafuso Philips");
  await verificaLayout(page, projeto.use.hasTouch ? alvosDaLigacao : { navegacao: ".nao-existe-no-desktop" });
  await semRolagemLateral(page, { tolerancia: 1 });
  await page.getByRole("button", { name: "Fechar cartões" }).click();

  // fechar o pedido por voz mostra o resumo e ESPERA: nada é gravado sem «confirmo» (ou o toque)
  await expect(page.getByTestId("ligacao-status")).toHaveText("Ouvindo…");
  await falar(page, "fecha o pedido");
  await expect.poll(async () => (await falas(page)).some((f) => /confirmo/i.test(f))).toBe(true);
  expect((await api.vivo()).estado).toBe("aberto");

  // mudo: a escuta para e a fala não segue
  await expect(page.getByTestId("ligacao-status")).toHaveText("Ouvindo…");
  await page.getByTestId("ligacao-mudo").click();
  await expect(page.getByTestId("ligacao-mic")).toContainText("Microfone desligado");
  await expect(page.getByTestId("ligacao-mudo")).toHaveAttribute("aria-pressed", "true");
  expect(await page.evaluate(() => (window as unknown as { __sr: unknown }).__sr)).toBeNull();
  await page.getByTestId("ligacao-mudo").click();
  await expect(page.getByTestId("ligacao-mic")).toContainText("Microfone aberto");
  // um «confirmo» solto dentro da janela do eco (JANELA_ECO_MS = 1500 ms depois da última fala do assistente) é descartado de propósito:
  // pode ser a própria voz do «diga confirmo» voltando pelo microfone. O teste espera a janela passar, como uma pessoa que responde depois da pergunta.
  await page.waitForTimeout(1700);

  await falar(page, "confirmo");
  await expect.poll(async () => (await api.vivo()).estado).toBe("nenhum");

  // desligar: resumo da ligação, sem áudio guardado
  await page.getByTestId("ligacao-desligar").click();
  const resumo = page.getByTestId("ligacao-resumo");
  await expect(resumo).toBeVisible();
  await expect(resumo).toContainText("Ligação encerrada");
  await expect(resumo).toContainText(/Orçamento/);
  await expect(resumo).toContainText("O áudio foi descartado");
  await verificaLayout(page, projeto.use.hasTouch ? { navegacao: ".lig-fim .btn", conteudo: ".lig-fim .endcard" } : { navegacao: ".nao-existe-no-desktop" });
  await page.getByTestId("ligacao-voltar").click();
  await expect(page.getByTestId("ligacao-resumo")).toHaveCount(0);
  // a conversa falada ficou no histórico do chat (só texto)
  await expect(page.getByTestId("painel-ia").locator(".m.eu").first()).toContainText(/cliente maria souza/i);
  expect(erros).toEqual([]);
  await context.close();
});

test("ligação sem reconhecimento de voz no aparelho: avisa e deixa o chat por texto", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const projeto = testInfo.project;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  await falsificarVoz(context, { reconhece: false });
  const page = await context.newPage();
  await preparar(page, `sem.${projeto.name}.${Date.now()}`);
  await abrirLigacao(page);
  await expect(page.getByTestId("ligacao-sem-voz")).toBeVisible();
  await expect(page.getByTestId("ligacao-iniciar")).toBeDisabled();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("ligacao-voz")).toHaveCount(0);
  await expect(page.getByTestId("painel-ia")).toBeVisible(); // o chat por texto segue funcionando
  await context.close();
});
