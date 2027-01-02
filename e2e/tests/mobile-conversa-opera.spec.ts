import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { vigiarErrosDaPagina } from "./helpers/erros-pagina";
import { TEMPO } from "./helpers/tempos";

// CO-01: a Conversa que opera o ERP. Roteiro de venda por texto, toque e voz; o pedido vivo é o MESMO orçamento da tela de Orçamentos.
// A API do E2E usa a IA FALSA (NITROUS_AI_FAKE) e a transcrição SIMULADA (NITROUS_STT_PROVEDOR=simulado): nada fala com um provedor de verdade.
// Roda no desktop e em todos os perfis de toque.
const semAlvoDeToque = { navegacao: ".nao-existe-no-desktop" };
const alvosDoPainel = { navegacao: ".assist .comp button, .assist .sh-head .icon-btn", conteudo: ".assist" };

async function preparar(page: Page, sufixo: string) {
  const email = `co01.${sufixo}@nitrous.test`;
  await cadastrarEmpresa(page, "Empresa CO01", email, { nome: "Admin CO01" });
  const { cabecalho: h, get, post } = await apiLogada(page.request, email);
  const lojas = await get("/lojas");
  const loja = lojas[0].id as string;
  await post("/clientes", { tipo_pessoa: "PF", nome: "Maria Souza", email: `maria.${sufixo}@nitrous.test` });
  for (const nome of ["Parafuso Sextavado", "Parafuso Philips", "Cabo USB"]) await post("/produtos", { nome, custo: "10,00", lojas: [{ loja_id: loja, atual: "20" }] });
  const orcamentos = async () => (await get("/orcamentos")).items as { id: string; total: string; cliente_nome: string }[];
  const vivo = async () => (await get("/ia/pedido-vivo")).pedido;
  return { h, orcamentos, vivo };
}

async function abrirPainel(page: Page) {
  await page.getByTestId("assistente-ia").click();
  const painel = page.getByTestId("painel-ia");
  await expect(painel).toBeVisible();
  return painel;
}

async function falar(painel: ReturnType<Page["getByTestId"]>, texto: string) {
  await painel.getByLabel("Mensagem para o Assistente").fill(texto);
  await painel.getByRole("button", { name: "Enviar" }).click();
}

test("monta um orçamento conversando: comandos sem IA, escolha, IA só quando precisa, resumo e confirmação", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.varredura);
  const projeto = testInfo.project;
  const toque = !!projeto.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const { erros } = vigiarErrosDaPagina(page);
  const api = await preparar(page, `${projeto.name}.${Date.now()}`);

  const painel = await abrirPainel(page);
  await falar(painel, "cliente maria souza");
  await expect(painel.getByTestId("cartao-cliente")).toContainText("Maria Souza");
  await expect(painel.getByTestId("selo-sem-ia").first()).toBeVisible();

  // ambiguidade: dois parafusos → chips; escolher por toque
  await falar(painel, "duas caixas de parafuso");
  const escolha = painel.getByTestId("cartao-escolha").last();
  await expect(escolha).toBeVisible();
  await escolha.getByRole("button", { name: /Parafuso Philips/ }).click();
  await expect(painel.getByTestId("cartao-carrinho").last()).toContainText("Parafuso Philips");
  await expect(painel.getByTestId("linha-qtd").last()).toHaveText("2");
  // o MESMO registro da tela de Orçamentos
  await expect.poll(async () => (await api.orcamentos()).length).toBe(1);
  expect((await api.orcamentos())[0]!.cliente_nome).toBe("Maria Souza");

  // desfazer sem IA
  await falar(painel, "tira o último");
  await expect(painel.getByTestId("cartao-carrinho").last()).toContainText("Nenhum item ainda");
  await expect.poll(async () => (await api.orcamentos()).length).toBe(0);
  await falar(painel, "volta");
  await expect(painel.getByTestId("cartao-carrinho").last()).toContainText("Parafuso Philips");
  await expect.poll(async () => (await api.orcamentos()).length).toBe(1);

  // frase que o interpretador local não entende: com pedido em andamento, a pessoa toca em «Tentar com a IA» e a IA (falsa) traduz; sem o selo «sem IA»
  await falar(painel, "me arruma 3 cabo");
  await painel.getByTestId("tentar-ia").click(); // a IA nunca entra sozinha: a pessoa pede
  const ultima = painel.locator(".m.ia").last();
  await expect(ultima.getByTestId("cartao-carrinho")).toContainText("Cabo USB");
  await expect(ultima.getByTestId("selo-sem-ia")).toHaveCount(0);

  // stepper por toque e condição
  await painel.getByTestId("cartao-carrinho").last().getByRole("button", { name: "Aumentar" }).first().click();
  await expect(painel.getByTestId("linha-qtd").last()).toHaveText(/3|2/);
  await falar(painel, "à vista");
  await expect(painel.getByTestId("cartao-condicoes").last()).toContainText("À vista");

  // tela cheia com o Pedido vivo ao lado (computador e tablet largos); no celular o painel já é tela cheia
  // o corte é a largura da janela (≤ 600 px o painel já é tela cheia), nunca o nome do perfil
  const largura = page.viewportSize()?.width ?? 0;
  const estreito = largura <= 600;
  if (!estreito) {
    await page.getByTestId("ia-expandir").click();
    await expect(page.getByTestId("assistente-cheia")).toBeVisible();
  }
  const largo = largura >= 900;
  if (largo && !estreito) await expect(page.getByTestId("pedido-vivo")).toBeVisible();
  else { await page.getByTestId("vivo-barra").click(); await expect(page.getByTestId("pedido-vivo")).toBeVisible(); }

  // «confirmo» sem resumo NÃO gera: mostra o resumo e espera
  await falar(painel, "confirmo");
  await expect(painel.getByTestId("cartao-confirmacao")).toBeVisible();
  expect((await api.vivo()).estado).toBe("aberto");
  await verificaLayout(page, toque ? alvosDoPainel : semAlvoDeToque); // inclui «sem rolagem horizontal» (360 px incluso)
  await semRolagemLateral(page, { tolerancia: 1 });

  // confirmar por toque
  await painel.getByTestId("gerar-orcamento").click();
  await expect(painel.getByTestId("cartao-sucesso")).toContainText("Orçamento");
  expect((await api.vivo()).estado).toBe("nenhum");
  await painel.getByTestId("abrir-pedido").click();
  await expect(page).toHaveURL(/\/orcamentos\/[0-9a-f-]{36}$/);
  await expect(page.getByText("Maria Souza").first()).toBeVisible();
  expect(erros).toEqual([]);
  await context.close();
});

// reconhecimento de voz do navegador, simulado: entrega «cliente maria souza» e termina quando parar
async function reconhecimentoFalso(context: BrowserContext) {
  await context.addInitScript(() => {
    class Falso {
      lang = ""; interimResults = false; continuous = false; maxAlternatives = 1;
      onresult: ((e: unknown) => void) | null = null; onerror: ((e: unknown) => void) | null = null; onend: (() => void) | null = null;
      entregue = false;
      entregar() { if (this.entregue) return; this.entregue = true; const r = Object.assign([{ transcript: "cliente maria souza" }], { isFinal: true }); this.onresult?.({ resultIndex: 0, results: [r] }); }
      start() { setTimeout(() => this.entregar(), 60); }
      stop() { setTimeout(() => { this.entregar(); this.onend?.(); }, 20); } // como no navegador: o texto final sempre chega antes do fim, mesmo parando logo
      abort() { this.onend?.(); }
    }
    Object.assign(window, { webkitSpeechRecognition: Falso, SpeechRecognition: Falso });
  });
}

test("voz: o texto ouvido aparece editável e só segue com «Enviar»", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const projeto = testInfo.project;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  await reconhecimentoFalso(context);
  const page = await context.newPage();
  const api = await preparar(page, `voz.${projeto.name}.${Date.now()}`);
  const painel = await abrirPainel(page);
  const mic = painel.getByTestId("ia-mic");
  await expect(mic).toBeEnabled();
  await mic.click(); // toque uma vez: começa; de novo: para
  await expect(painel.getByTestId("ia-transcricao")).toContainText(/Ouvindo|Transcrição/);
  await mic.click();
  await expect(painel.getByTestId("ia-transcricao")).toContainText("Transcrição da voz");
  const campo = painel.getByLabel("Mensagem para o Assistente");
  await expect(campo).toHaveValue("cliente maria souza");
  expect((await api.vivo()).estado).toBe("nenhum"); // nada seguiu sozinho
  await campo.fill("cliente maria");
  await painel.getByRole("button", { name: "Enviar" }).click();
  await expect(painel.getByTestId("cartao-cliente")).toContainText("Maria Souza");
  await expect(painel.locator(".m.eu").last()).toContainText("cliente maria");
  await context.close();
});

// Causa da falha rara «Ouvindo…» para sempre: o toque era medido pelo relógio do momento em que o tratador roda. Com a página ocupada entre
// o pointerdown e o pointerup (máquina carregada), um toque rápido passava de 700 ms e virava «segurar para falar»: o próprio toque parava a
// gravação e o segundo toque começava outra, que nunca termina. Aqui a página fica 900 ms ocupada entre o pointerdown e o pointerup.
test("voz: um toque rápido com a página ocupada não vira «segurar para falar»", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  await reconhecimentoFalso(context);
  const page = await context.newPage();
  await preparar(page, `vozlenta.${testInfo.project.name}.${Date.now()}`);
  const painel = await abrirPainel(page);
  const mic = painel.getByTestId("ia-mic");
  await expect(mic).toBeEnabled();
  // toque rápido (os dois eventos nascem juntos) cujo tratador só roda 900 ms depois: o relógio do tratador diria «segurou»
  const subir = await mic.evaluateHandle((el) => {
    const opcoes = { bubbles: true, pointerType: "touch", isPrimary: true };
    const descer = new PointerEvent("pointerdown", opcoes);
    const soltar = new PointerEvent("pointerup", opcoes); // criado junto: a hora do toque é a mesma
    el.dispatchEvent(descer);
    return soltar;
  });
  await expect(mic).toHaveAttribute("aria-pressed", "true"); // o React já pintou a gravação
  await mic.evaluate((el, soltar) => {
    const t = performance.now();
    while (performance.now() - t < 900) { /* página ocupada: o tratador do pointerup só roda agora */ }
    el.dispatchEvent(soltar);
  }, subir);
  await expect(mic).toHaveAttribute("aria-pressed", "true"); // continua gravando: o toque foi rápido
  await mic.click();
  await expect(painel.getByTestId("ia-transcricao")).toContainText("Transcrição da voz");
  await context.close();
});

test("voz sem reconhecimento no navegador: o áudio vai ao servidor (transcrição simulada)", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const projeto = testInfo.project;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  await context.addInitScript(() => {
    Object.assign(window, { webkitSpeechRecognition: undefined, SpeechRecognition: undefined });
    Object.defineProperty(navigator, "mediaDevices", { configurable: true, value: { getUserMedia: async () => ({ getTracks: () => [{ stop() { /* fake */ } }] }) } });
    class Gravador {
      state = "inactive"; mimeType = "audio/webm";
      ondataavailable: ((e: { data: Blob }) => void) | null = null; onstop: (() => void) | null = null;
      start() { this.state = "recording"; }
      stop() { this.state = "inactive"; this.ondataavailable?.({ data: new Blob([new Uint8Array([0x1a, 0x45, 0xdf, 0xa3]), "SIMULADO:cliente maria souza"]) }); setTimeout(() => this.onstop?.(), 5); }
    }
    Object.assign(window, { MediaRecorder: Gravador });
  });
  const page = await context.newPage();
  await preparar(page, `srv.${projeto.name}.${Date.now()}`);
  const painel = await abrirPainel(page);
  const mic = painel.getByTestId("ia-mic");
  await expect(mic).toBeEnabled();
  await mic.click();
  await expect(mic).toHaveAttribute("aria-pressed", "true"); // gravando
  await page.waitForTimeout(500); // meio segundo de «fala»: o servidor recusa áudio com menos de 0,3 s
  await mic.click();
  await expect(painel.getByTestId("ia-transcricao")).toContainText("pelo servidor");
  await expect(painel.getByLabel("Mensagem para o Assistente")).toHaveValue("cliente maria souza");
  await context.close();
});
