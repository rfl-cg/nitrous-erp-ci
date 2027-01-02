import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout, aplicarTema, emTodasAsLarguras } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { clienteApi, emailUnico, SENHA, entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { barraCelular, ehCelular } from "./helpers/navegacao";

// LX-08: contagem de estoque por leitor. A gerência abre a contagem (Estoque › Contagens); quem conta usa o celular (/campo/contagem), às
// cegas: nunca vê o saldo do sistema, e o que contar sem sinal sobe sozinho quando o sinal volta, sem duplicar. A gerência vê a proposta
// (saldo no bip, vendido no meio, diferença), aprova a diferença grande, fecha (lança no estoque) e desfaz em até 24 h.
// A câmera e o BarcodeDetector são simulados (fila `window.__leituras`), como no spec do leitor (VC-09). Roda no desktop e nos perfis de toque.

const run = Date.now().toString(36);

const gtin = (base: string) => base + String((10 - (Array.from(base).reverse().reduce((s, c, i) => s + Number(c) * (i % 2 ? 1 : 3), 0) % 10)) % 10);
const semente = String(Math.floor(Math.random() * 9000) + 1000);
const EAN_ARROZ = gtin(`78901${semente}001`);
const EAN_FEIJAO = gtin(`78901${semente}002`);
const EAN_PARAFUSO = gtin(`78901${semente}003`);

function simularCamera() {
  const w = window as unknown as Record<string, unknown>;
  w.__leituras = [] as string[];
  w.BarcodeDetector = class {
    static async getSupportedFormats() {
      return ["ean_13", "ean_8", "upc_a", "upc_e", "itf", "code_128", "code_39", "qr_code"];
    }
    async detect() {
      const v = (w.__leituras as string[]).shift();
      return v ? [{ rawValue: v }] : [];
    }
  };
  navigator.mediaDevices.getUserMedia = async () => {
    const c = document.createElement("canvas");
    c.width = 640;
    c.height = 480;
    const g = c.getContext("2d")!;
    setInterval(() => {
      g.fillStyle = `hsl(${Math.random() * 360} 30% 30%)`;
      g.fillRect(0, 0, 640, 480);
    }, 100);
    return c.captureStream(15);
  };
}
const ler = (page: Page, codigo: string) => page.evaluate((c) => (window as unknown as { __leituras: string[] }).__leituras.push(c), codigo);
test.describe.serial("Contagem de estoque (LX-08)", () => {
  let ctx: BrowserContext;
  let campoCtx: BrowserContext;
  let ger: Page; // a gerência (computador ou celular, conforme o perfil)
  let campo: Page; // quem conta
  let toque = false;
  let h: Record<string, string> = {};
  let lojaId = "";
  let contagemId = "";
  let emailContador = "";
  let email = "";
  const ids: Record<string, string> = {};
  const arroz = `Arroz Contagem ${run}`;
  const feijao = `Feijão Contagem ${run}`;
  const parafuso = `Parafuso Contagem ${run}`;

  const saldoDe = async (item: string) => {
    const p = await (await ger.request.get(`/v1/produtos/${item}`, { headers: h })).json();
    return Number(p.lojas.find((l: { loja_id: string }) => l.loja_id === lojaId).atual);
  };
  const linhaDe = (page: Page, nome: string) => page.getByTestId("contagem-item").filter({ hasText: nome });

  test.beforeAll(async ({ browser }, info) => {
    toque = !!info.project.use.hasTouch;
    const sufixo = info.project.name;
    ctx = await contextoDoPerfil(browser, info);
    await ctx.addInitScript(simularCamera);
    ger = await ctx.newPage();
    test.setTimeout(TEMPO.fluxo);
    email = emailUnico("contagem", info);
    const conta = await cadastrarConfirmado(ger.request, "/v1/auth/cadastro?modo=cookie", {
      data: { empresa: `Contagem ${run} ${sufixo}`, nome: "Admin Contagem", email, senha: SENHA },
    });
    expect(conta.ok(), await conta.text()).toBeTruthy();
    h = { Authorization: `Bearer ${(await conta.json()).access_token}` };
    const acesso = await ger.request.post("/v1/primeiro-acesso/encerrar", { headers: h, data: { acao: "dispensar" } });
    expect(acesso.ok(), await acesso.text()).toBeTruthy();
    campoCtx = await contextoDoPerfil(browser, info);
    await campoCtx.addInitScript(simularCamera);
    campo = await campoCtx.newPage();
    const login = await campo.request.post("/v1/auth/login?modo=cookie", { data: { email, senha: SENHA } });
    expect(login.ok(), await login.text()).toBeTruthy();
    lojaId = (await (await ger.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const api = clienteApi(ger.request, h as { Authorization: string });
    const produto = async (nome: string, codigo_barras: string, atual: string) => {
      ids[nome] = (await api.post("/produtos", { nome, codigo_barras, custo: "10,00", lojas: [{ loja_id: lojaId, atual }] })).id;
    };
    await produto(arroz, EAN_ARROZ, "8");
    await produto(feijao, EAN_FEIJAO, "8");
    await produto(parafuso, EAN_PARAFUSO, "100");
    // quem só conta: grupo com a permissão de contar e mais nada
    const g = await ger.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Contadores", permissoes: ["estoque.contagens.contar"] } });
    expect(g.ok(), await g.text()).toBeTruthy();
    emailContador = emailUnico("contador", info);
    const f = await ger.request.post("/v1/funcionarios", {
      headers: h,
      data: { nome: "Contador da Loja", email: emailContador, lojas: [lojaId], horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] }, acesso: { permitir: true, grupo_id: (await g.json()).id, senha: SENHA } },
    });
    expect(f.ok(), await f.text()).toBeTruthy();
  });
  test.afterAll(async () => {
    await campoCtx?.close();
    await ctx?.close();
  });

  test("a gerência abre a contagem em Estoque › Contagens", async () => {
    await ger.goto("/estoque/contagens");
    await expect(ger.getByRole("heading", { level: 1, name: "Contagens" })).toBeVisible();
    await ger.getByTestId("contagem-nova").click();
    await ger.getByTestId("contagem-nome").fill(`Inventário ${run}`);
    await ger.getByTestId("contagem-criar").click();
    await expect(ger.getByRole("heading", { level: 1 })).toContainText("Contagem nº 1");
    await expect(ger.getByTestId("contagem-status")).toHaveText("Aberta");
    await expect(ger.getByTestId("contagem-sem-itens")).toBeVisible();
    await expect(ger).toHaveURL(/\/estoque\/contagens\/[0-9a-f-]{36}$/);
    contagemId = ger.url().split("/").pop()!;
    if (toque) await verificaLayout(ger, { navegacao: ".top, .gv", formularios: true });
  });

  test("quem conta bipa, informa a quantidade e NÃO vê o saldo do sistema", async () => {
    await campo.goto("/campo/contagem");
    await expect(campo.getByTestId("contagem")).toBeVisible();
    await expect(campo.getByTestId("contagem-video")).toBeVisible();
    await ler(campo, EAN_ARROZ);
    const lido = campo.getByTestId("contagem-lido");
    await expect(lido).toBeVisible();
    await expect(campo.getByTestId("contagem-lido-nome")).toHaveText(arroz);
    // contagem cega: nem «no sistema» nem o saldo de 8 aparecem
    await expect(campo.getByTestId("contagem")).not.toContainText(/no sistema|saldo|estoque atual/i);
    await expect(campo.getByTestId("contagem-qtd")).toHaveValue(""); // nada de saldo sugerido no campo «Contei»
    if (toque) await verificaLayout(campo, { navegacao: ".cp-lc-lan, .cp-ct .btn, .cp-lc-ok, .cp-ct-lido input", conteudo: ".cp-ct" });
    await campo.getByTestId("contagem-qtd").fill("7");
    await campo.getByTestId("contagem-gravar").click();
    await expect(campo.getByText(`Registrado: ${arroz} · 7`)).toBeVisible();
    await expect(campo.getByTestId("contagem-lido")).toHaveCount(0);
    const linha = campo.getByTestId("contagem-hist-item").filter({ hasText: arroz });
    await expect(linha).toBeVisible();
    await expect(linha).toContainText("quantidade contada: 7 no total");
    await expect(campo.getByTestId("contagem")).not.toContainText(/no sistema|saldo/i);
  });

  test("sem sinal: a leitura fica no aparelho (com a hora do bip) e sobe sozinha quando o sinal volta, uma vez só", async () => {
    await campo.getByTestId("contagem-codigo").fill(EAN_FEIJAO);
    await campo.getByTestId("contagem-buscar").click();
    await expect(campo.getByTestId("contagem-lido-nome")).toHaveText(feijao);
    await campo.getByRole("button", { name: "Outro produto" }).click();
    await campoCtx.setOffline(true);
    await expect(async () => {
      // a rede só cai para o app depois de uma falha ou do evento do navegador
      await campo.evaluate(() => window.dispatchEvent(new Event("offline")));
      await expect(campo.getByTestId("contagem-sem-sinal")).toBeVisible({ timeout: 1000 });
    }).toPass({ timeout: 10_000 });
    await ler(campo, EAN_FEIJAO);
    await expect(campo.getByTestId("contagem-lido-nome")).toHaveText(feijao); // achou no aparelho
    await campo.getByTestId("contagem-qtd").fill("7");
    await campo.getByTestId("contagem-gravar").click();
    const espera = campo.getByTestId("contagem-espera").filter({ hasText: feijao });
    await expect(espera).toContainText("aguardando conexão");
    // o que o gerente vê ainda não tem o feijão
    await campoCtx.setOffline(false);
    await campo.evaluate(() => window.dispatchEvent(new Event("online")));
    await expect(campo.getByTestId("contagem-espera")).toHaveCount(0, { timeout: 30_000 });
    await expect(campo.getByTestId("contagem-hist-item").filter({ hasText: feijao })).toHaveCount(1, { timeout: 20_000 });
    // e a repetição do mesmo envio não duplica (a chave é a mesma): um registro só
    const r = await ger.request.get(`/v1/contagens/${contagemId}`, { headers: h });
    const txt = await r.text();
    expect(r.ok(), txt).toBeTruthy();
    expect(JSON.parse(txt).itens.find((i: { nome: string }) => i.nome === feijao).leituras, txt).toBe(1);
  });

  test("a gerência vê a proposta: saldo no bip, o que se vendeu no meio e a diferença", async () => {
    // a loja vende 1 arroz depois do bip
    const v = await ger.request.post("/v1/ajustes-estoque", { headers: h, data: { tipo: "saida", itens: [{ item_id: ids[arroz], quantidade: "1" }] } });
    expect(v.ok(), await v.text()).toBeTruthy();
    // um contador (pela API) conta 10 dos 100 parafusos: diferença grande
    const l = await ger.request.post(`/v1/contagens/${contagemId}/leituras`, { headers: h, data: { item_id: ids[parafuso], quantidade: "10", chave: `p-${run}` } });
    expect(l.ok(), await l.text()).toBeTruthy();
    await ger.goto(`/estoque/contagens/${contagemId}`);
    const a = linhaDe(ger, arroz);
    await expect(a).toContainText("−1"); // 8 no bip − 1 vendido; contou 7: falta 1, não 2
    await expect(a).toContainText("Diferença");
    await expect(linhaDe(ger, feijao)).toContainText("−1");
    await expect(linhaDe(ger, parafuso)).toContainText("Precisa aprovar");
    await expect(ger.getByTestId("contagem-pendentes")).toContainText("1 produto tem divergência acima de 20 %");
    await expect(ger.getByTestId("contagem-fechar")).toBeDisabled();
    const perfil = ger.viewportSize()!;
    await emTodasAsLarguras(ger, async ({ width, tema: theme }) => {
      await verificaLayout(ger, { navegacao: toque ? ".top, .gv" : "[inert]", conteudo: "[data-testid=contagem-itens], [data-testid=contagem-pendentes]" });
      await ger.screenshot({ path: test.info().outputPath(`contagem-${width}-${theme}.png`), fullPage: true });
    }, { larguras: toque ? [perfil.width] : [1920, 1366], altura: perfil.height });
    await ger.setViewportSize(perfil);
    await aplicarTema(ger, "light");
  });

  test("recontar: o contador vê o produto na lista dele (sem saldo) e a contagem anterior deixa de valer", async () => {
    await linhaDe(ger, parafuso).getByTestId("contagem-recontar").click();
    await expect(linhaDe(ger, parafuso)).toContainText("Aguardando recontagem");
    await campo.goto("/campo/contagem");
    const recontar = campo.getByTestId("contagem-recontar");
    await expect(recontar).toContainText(parafuso);
    await expect(recontar).not.toContainText(/saldo|no sistema/i);
    await recontar.getByRole("button", { name: parafuso }).click();
    await campo.getByTestId("contagem-qtd").fill("90");
    await campo.getByTestId("contagem-gravar").click();
    await expect(campo.getByText(`Registrado: ${parafuso} · 90`)).toBeVisible();
    await expect(campo.getByTestId("contagem-hist-item").filter({ hasText: parafuso })).toContainText("quantidade contada: 90 no total");
    await ger.reload();
    await expect(linhaDe(ger, parafuso)).toContainText("−10"); // 90 de 100: 10 % e R$ 100, dentro do limite
    await expect(ger.getByTestId("contagem-pendentes")).toHaveCount(0);
  });

  test("diferença grande pede a aprovação do gerente; depois fecha, lança no estoque e dá para desfazer", async () => {
    // outro produto com diferença grande: arroz de novo, agora contando 2 (de 8)
    const l = await ger.request.post(`/v1/contagens/${contagemId}/leituras`, { headers: h, data: { item_id: ids[arroz], quantidade: "2", modo: "substituir", chave: `a2-${run}` } });
    expect(l.ok(), await l.text()).toBeTruthy();
    await ger.reload();
    await expect(linhaDe(ger, arroz)).toContainText("Precisa aprovar");
    await expect(ger.getByTestId("contagem-fechar")).toBeDisabled();
    await linhaDe(ger, arroz).getByTestId("contagem-aprovar").click();
    await expect(linhaDe(ger, arroz)).toContainText("aprovado por Admin Contagem");
    await expect(ger.getByTestId("contagem-fechar")).toBeEnabled();
    await ger.getByTestId("contagem-fechar").click();
    await ger.getByRole("button", { name: "Fechar contagem", exact: true }).last().click();
    await expect(ger.getByTestId("contagem-status")).toHaveText("Fechada");
    // arroz: a nova contagem (2) veio depois da venda, então o saldo no bip já era 7 → ajuste −5 → 2; feijão 8 → 7; parafuso 100 → 90
    expect(await saldoDe(ids[arroz])).toBe(2);
    expect(await saldoDe(ids[feijao])).toBe(7);
    expect(await saldoDe(ids[parafuso])).toBe(90);
    await expect(linhaDe(ger, arroz)).toContainText("Ajustada");
    // quem conta não consegue mais gravar nesta contagem (e a leitura recusada não some: vai para conferir)
    await ger.getByTestId("contagem-desfazer").click();
    await ger.getByRole("button", { name: "Desfazer contagem", exact: true }).last().click();
    await expect(ger.getByTestId("contagem-status")).toHaveText("Desfeita");
    expect(await saldoDe(ids[arroz])).toBe(7); // o saldo volta ao que era antes da contagem (a venda de 1 continua)
    expect(await saldoDe(ids[feijao])).toBe(8);
    expect(await saldoDe(ids[parafuso])).toBe(100);
    await expect(ger.getByTestId("contagem-desfazer")).toHaveCount(0);
    // a lista mostra a contagem desfeita
    await ger.goto("/estoque/contagens");
    await expect(ger.getByTestId("contagem-linha").filter({ hasText: `Inventário ${run}` })).toContainText("Desfeita");
    if (toque) await verificaLayout(ger, { navegacao: ".top, .gv", conteudo: "[data-testid=contagens-tabela], [data-testid=contagem-linha]" });
  });

  test("a leitura que chega depois de a contagem fechar é recusada e fica para conferir, nunca some", async () => {
    await campo.goto("/campo/contagem");
    // nova contagem aberta pela gerência e fechada logo em seguida, com o contador ainda na tela antiga
    const c2 = await (await ger.request.post("/v1/contagens", { headers: h, data: { nome: `Curta ${run}` } })).json();
    await campo.reload();
    await expect(campo.getByTestId("contagem")).toContainText(`Curta ${run}`);
    await ger.request.post(`/v1/contagens/${c2.id}/cancelar`, { headers: h });
    await ler(campo, EAN_ARROZ);
    await campo.getByTestId("contagem-qtd").fill("3");
    await campo.getByTestId("contagem-gravar").click();
    const recusada = campo.getByTestId("contagem-recusada");
    await expect(recusada).toContainText("Não foi aceita", { timeout: 20_000 });
    await recusada.getByRole("button", { name: "Descartar" }).click();
    await expect(campo.getByTestId("contagem-recusada")).toHaveCount(0);
  });

  test("quem só tem a permissão de contar usa a contagem e nada mais do Modo vendedor", async ({ browser }, info) => {
    const c2 = await contextoDoPerfil(browser, info);
    await c2.addInitScript(simularCamera);
    const p = await c2.newPage();
    await entrar(p, emailContador, { exato: true, aguardarSaida: true });
    await p.goto("/campo");
    await expect(p).toHaveURL(/\/campo\/contagem$/);
    await expect(p.getByTestId("campo")).toBeVisible();
    await expect(p.getByRole("navigation", { name: "Modo vendedor" })).toHaveCount(0); // sem catálogo nem pedido
    // no celular a barra é a da pessoa (CEL-01): também sem «Vender» nem «Pedidos»
    if (await ehCelular(p)) {
      await expect(barraCelular(p)).toBeVisible();
      await expect(barraCelular(p).locator(".cel-lugar-nome").filter({ hasText: /^(Vender|Pedidos)/ })).toHaveCount(0);
    }
    // a gerência abre uma contagem; ele a vê (sem o saldo) e conta pela API que a tela usa
    const c3 = await (await ger.request.post("/v1/contagens", { headers: h, data: { nome: `Só contar ${run}` } })).json();
    await p.reload();
    await expect(p.getByTestId("contagem")).toContainText(`Só contar ${run}`);
    await expect(p.getByTestId("contagem")).not.toContainText(/saldo|no sistema/i);
    const busca = p.getByTestId("contagem-codigo");
    await busca.fill(EAN_ARROZ);
    await p.getByTestId("contagem-buscar").click();
    await expect(p.getByTestId("contagem-lido-nome")).toHaveText(arroz); // sem catálogo no aparelho, o servidor acha (sem saldo)
    await p.getByTestId("contagem-qtd").fill("5");
    await p.getByTestId("contagem-gravar").click();
    await expect(p.getByTestId("contagem-hist-item")).toContainText("quantidade contada: 5 no total");
    await c2.setOffline(true);
    await expect(p.getByTestId("contagem-sem-sinal")).toBeVisible();
    await ler(p, EAN_ARROZ);
    await expect(p.getByTestId("contagem-lido-nome")).toHaveText(arroz);
    await p.getByTestId("contagem-qtd").fill("1");
    await p.getByTestId("contagem-gravar").click();
    await expect(p.getByTestId("contagem-espera")).toContainText("aguardando conexão");
    await c2.setOffline(false);
    await expect(p.getByTestId("contagem-espera")).toHaveCount(0, { timeout: 30_000 });
    // o que ele NÃO pode: ver a proposta
    const login = await p.request.post("/v1/auth/login?modo=token", { data: { email: emailContador, senha: SENHA } });
    expect(login.ok(), await login.text()).toBeTruthy();
    const token = (await login.json()).access_token;
    const ver = await p.request.get(`/v1/contagens/${c3.id}`, { headers: { Authorization: `Bearer ${token}` } });
    expect(ver.status()).toBe(403);
    await ger.request.post(`/v1/contagens/${c3.id}/cancelar`, { headers: h });
    await c2.close();
  });

  test("acima de 200 leituras o total de itens contados continua na tela", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    const c4 = await (await ger.request.post("/v1/contagens", { headers: h, data: { nome: `Longa ${run}` } })).json();
    const contar = async (item: string, chave: string) => {
      const r = await ger.request.post(`/v1/contagens/${c4.id}/leituras`, { headers: h, data: { item_id: item, quantidade: "1", chave } });
      expect(r.ok(), await r.text()).toBeTruthy();
    };
    // o arroz é lido uma vez e fica fora das 200 leituras mais recentes
    await contar(ids[arroz], `l0-${run}`);
    for (let i = 1; i <= 200; i++) await contar(ids[feijao], `l${i}-${run}`);
    await campo.goto("/campo/contagem");
    await expect(campo.getByTestId("contagem")).toContainText(`Longa ${run}`);
    await expect(campo.getByTestId("contagem-hist-item").first()).toBeVisible();
    // o total aparece na tela do celular; nas demais larguras ela não tem este quadro, como antes
    if (await ehCelular(campo)) await expect(campo.getByTestId("contagem-andamento")).toContainText("Itens contados: 2");
    await ger.request.post(`/v1/contagens/${c4.id}/cancelar`, { headers: h });
  });
});
